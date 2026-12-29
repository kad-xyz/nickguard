package nickguard_test

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// stubSource is a source whose rules, error and version the test changes.
// It implements only Source; wrappers below add the optional interfaces.
type stubSource struct {
	name  string
	loads atomic.Int32

	mu      sync.Mutex
	rules   []rule.Rule
	err     error
	version string
	block   chan struct{} // when set, Load waits for it or for ctx
	entered chan struct{} // when set, Load signals it on entry
}

func newStub(name string, rules ...rule.Rule) *stubSource {
	return &stubSource{name: name, rules: rules, version: "1"}
}

func (s *stubSource) Name() string { return s.name }

func (s *stubSource) Load(ctx context.Context) ([]rule.Rule, error) {
	s.loads.Add(1)
	s.mu.Lock()
	rules, err, block, entered := s.rules, s.err, s.block, s.entered
	s.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	return append([]rule.Rule(nil), rules...), nil
}

// set replaces the rules, clears the error and sets the version.
func (s *stubSource) set(version string, rules ...rule.Rule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rules, s.err, s.version = rules, nil, version
}

func (s *stubSource) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

func (s *stubSource) setBlock(block, entered chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.block, s.entered = block, entered
}

// versioned adds Versioned to a stub.
type versioned struct{ *stubSource }

func (v versioned) Version(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.version, nil
}

// polled adds Versioned and Poller to a stub.
type polled struct {
	versioned
	interval time.Duration
}

func (p polled) PollInterval() time.Duration { return p.interval }

// notifying adds Notifier to a stub.
type notifying struct {
	*stubSource
	events chan struct{}
}

func (n notifying) Notify(context.Context) <-chan struct{} { return n.events }

// recorder collects ReloadInfo values.
type recorder struct {
	mu    sync.Mutex
	infos []nickguard.ReloadInfo
}

func (rec *recorder) record(info nickguard.ReloadInfo) {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	rec.infos = append(rec.infos, info)
}

func (rec *recorder) all() []nickguard.ReloadInfo {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return append([]nickguard.ReloadInfo(nil), rec.infos...)
}

func (rec *recorder) last(t *testing.T) nickguard.ReloadInfo {
	t.Helper()
	all := rec.all()
	if len(all) == 0 {
		t.Fatal("OnReload was never called")
	}
	return all[len(all)-1]
}

// zuk is a word no test pack rule matches.
func zuk(a rule.Action) rule.Rule { return r("зюк", rule.Token, a, "profanity", "t") }

func reload(t *testing.T, g *nickguard.Guard) {
	t.Helper()
	if err := g.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
}

// eventually fails the test unless cond holds within d.
func eventually(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %v waiting for %s", d, what)
		}
		time.Sleep(time.Millisecond)
	}
}

// startRun runs g.Run in the background and returns a function that stops
// it and returns its result.
func startRun(t *testing.T, g *nickguard.Guard) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	var once sync.Once
	var err error
	stop = func() error {
		once.Do(func() {
			cancel()
			select {
			case err = <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("Run did not return within 5 seconds of cancellation")
			}
		})
		return err
	}
	t.Cleanup(func() { _ = stop() })
	return stop
}

func TestReloadReadsSources(t *testing.T) {
	src := newStub("s", zuk(rule.Block))
	g := newGuard(t, nickguard.WithSources(src))
	if n := src.loads.Load(); n != 0 {
		t.Fatalf("New loaded the source %d times, want 0", n)
	}
	expectAction(t, g, "зюк", rule.None)
	reload(t, g)
	expectAction(t, g, "зюк", rule.Block)
	expectAction(t, g, "хуй", rule.Block)
}

func TestReloadLayers(t *testing.T) {
	src := newStub("s", r("хуй", rule.Contains, rule.Off, "profanity", "t"))
	g := newGuard(t, nickguard.WithSources(src))
	expectAction(t, g, "хуй", rule.Block)
	reload(t, g)
	expectAction(t, g, "хуй", rule.None)

	src.set("2", r("хуй", rule.Contains, rule.Review, "profanity", "t"))
	reload(t, g)
	expectAction(t, g, "хуй", rule.Review)

	// A later source overrides an earlier one.
	later := newStub("later", r("хуй", rule.Contains, rule.Off, "profanity", "t"))
	g = newGuard(t, nickguard.WithSources(src, later))
	reload(t, g)
	expectAction(t, g, "хуй", rule.None)
}

func TestReloadSameKeyInSourceLastWins(t *testing.T) {
	src := newStub("s", zuk(rule.Block), zuk(rule.Review))
	g := newGuard(t, nickguard.WithSources(src))
	reload(t, g)
	expectAction(t, g, "зюк", rule.Review)
}

func TestReloadFailureKeepsLastGood(t *testing.T) {
	rec := &recorder{}
	src := newStub("s", zuk(rule.Block))
	g := newGuard(t, nickguard.WithSources(versioned{src}), nickguard.WithOnReload(rec.record))
	reload(t, g)

	boom := errors.New("boom")
	src.fail(boom)
	err := g.Reload(context.Background())
	if !errors.Is(err, boom) {
		t.Fatalf("Reload error = %v, want it to wrap %v", err, boom)
	}
	expectAction(t, g, "зюк", rule.Block)
	info := rec.last(t)
	if !info.Swapped || info.Err == nil || len(info.Sources) != 1 {
		t.Fatalf("info = %+v, want a swapped set with an error and one source", info)
	}
	st := info.Sources[0]
	if !st.Stale || !errors.Is(st.Err, boom) || st.Rules != 1 || st.Version != "1" || st.Name != "s" {
		t.Fatalf("source status = %+v, want stale with the last good rule and version", st)
	}
}

func TestReloadFailureOnFirstLoad(t *testing.T) {
	rec := &recorder{}
	src := newStub("s", zuk(rule.Block))
	src.fail(errors.New("boom"))
	g := newGuard(t, nickguard.WithSources(src), nickguard.WithOnReload(rec.record))
	if err := g.Reload(context.Background()); err == nil {
		t.Fatal("Reload succeeded, want an error")
	}
	expectAction(t, g, "хуй", rule.Block)
	expectAction(t, g, "зюк", rule.None)
	st := rec.last(t).Sources[0]
	if st.Stale || st.Rules != 0 || st.Err == nil {
		t.Fatalf("source status = %+v, want an empty source with an error", st)
	}
}

func TestReloadOneSourceFailsOtherUpdates(t *testing.T) {
	a := newStub("a", zuk(rule.Block))
	b := newStub("b")
	g := newGuard(t, nickguard.WithSources(a, b))
	reload(t, g)

	a.fail(errors.New("a is down"))
	b.set("2", r("бряк", rule.Token, rule.Review, "profanity", "t"))
	if err := g.Reload(context.Background()); err == nil {
		t.Fatal("Reload succeeded, want the error of a")
	}
	expectAction(t, g, "зюк", rule.Block)
	expectAction(t, g, "бряк", rule.Review)
}

func TestReloadWarnsUnknownLocale(t *testing.T) {
	rec := &recorder{}
	src := newStub("s", r("зюк", rule.Token, rule.Block, "profanity", "xx"))
	g := newGuard(t, nickguard.WithSources(src), nickguard.WithOnReload(rec.record))
	reload(t, g)
	expectAction(t, g, "зюк", rule.None)
	info := rec.last(t)
	found := false
	for _, w := range info.Warnings {
		if strings.Contains(w, "зюк") && strings.Contains(w, `"xx"`) {
			found = true
		}
	}
	if !found {
		t.Fatalf("warnings %q do not mention the rule with locale xx", info.Warnings)
	}
}

func TestReloadOnReload(t *testing.T) {
	rec := &recorder{}
	pack := testPack()
	// A rule of a pack that is not connected is dropped with a warning.
	pack.Rules = append(pack.Rules, r("бряк", rule.Token, rule.Block, "profanity", "xx"))
	src := newStub("s", zuk(rule.Block), zuk(rule.Review))
	g, err := nickguard.New(
		nickguard.WithPacks(pack),
		nickguard.WithSources(versioned{src}),
		nickguard.WithOnReload(rec.record),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	infos := rec.all()
	if len(infos) != 1 {
		t.Fatalf("New called OnReload %d times, want 1", len(infos))
	}
	first := infos[0]
	if !first.Swapped || first.Rules != len(pack.Rules)-1 || len(first.Warnings) == 0 ||
		first.Sources != nil || first.Err != nil || first.At.IsZero() {
		t.Fatalf("info from New = %+v", first)
	}

	before := time.Now()
	reload(t, g)
	src.fail(errors.New("boom"))
	_ = g.Reload(context.Background())
	infos = rec.all()
	if len(infos) != 3 {
		t.Fatalf("OnReload called %d times, want 3", len(infos))
	}
	ok := infos[1]
	if !ok.Swapped || ok.Err != nil || ok.At.Before(before) || ok.Rules != len(pack.Rules) ||
		len(ok.Sources) != 1 || ok.Sources[0] != (nickguard.SourceStatus{Name: "s", Rules: 2, Version: "1"}) {
		t.Fatalf("info after Reload = %+v", ok)
	}
	if infos[2].Err == nil || !infos[2].Sources[0].Stale {
		t.Fatalf("info after a failed Reload = %+v", infos[2])
	}
}

func TestReloadCancelledDuringLoad(t *testing.T) {
	src := newStub("s", zuk(rule.Block))
	g := newGuard(t, nickguard.WithSources(src))
	reload(t, g)

	entered := make(chan struct{}, 1)
	src.set("2", zuk(rule.Review))
	src.setBlock(make(chan struct{}), entered)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-entered
		cancel()
	}()
	err := g.Reload(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Reload error = %v, want context.Canceled", err)
	}
	expectAction(t, g, "зюк", rule.Block)
}

// A cancellation while the set is being compiled, after every source has
// loaded, leaves the set, the cached rules and their version in place.
func TestReloadCancelledDuringBuild(t *testing.T) {
	var onSeparator func() // called by every separator test when set
	opts := normalize.DefaultOptions()
	opts.IsSeparator = func(c rune) bool {
		if onSeparator != nil {
			onSeparator()
		}
		return normalize.DefaultSeparator(c)
	}
	rec := &recorder{}
	src := newStub("s", zuk(rule.Block))
	g := newGuard(t,
		nickguard.WithSources(versioned{src}),
		nickguard.WithNormalize(opts),
		nickguard.WithOnReload(rec.record),
	)
	reload(t, g)

	src.set("2", zuk(rule.Review))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	onSeparator = cancel
	err := g.Reload(ctx)
	onSeparator = nil
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Reload error = %v, want context.Canceled", err)
	}
	info := rec.last(t)
	if info.Swapped || !errors.Is(info.Err, context.Canceled) {
		t.Errorf("info = %+v, want a set not swapped and context.Canceled", info)
	}
	if st := info.Sources[0]; st.Err != nil || st.Version != "2" {
		t.Errorf("source status = %+v, want a load that succeeded before the cancellation", st)
	}
	expectAction(t, g, "зюк", rule.Block)

	// A failed load falls back to the cached rules: still the first ones.
	src.fail(errors.New("boom"))
	if err := g.Reload(context.Background()); err == nil {
		t.Fatal("Reload succeeded, want the error of the source")
	}
	if st := rec.last(t).Sources[0]; !st.Stale || st.Version != "1" {
		t.Errorf("source status = %+v, want stale with version 1", st)
	}
	expectAction(t, g, "зюк", rule.Block)
}

func TestReloadConcurrentWithCheck(t *testing.T) {
	src := newStub("s")
	g := newGuard(t, nickguard.WithSources(src))
	variant := func(i int) rule.Action {
		if i%2 == 0 {
			return rule.Block
		}
		return rule.Review
	}

	stop := make(chan struct{})
	var checkers sync.WaitGroup
	for i := 0; i < 32; i++ {
		checkers.Add(1)
		go func() {
			defer checkers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if a := g.Check("зюк").Action; a != rule.None && a != rule.Block && a != rule.Review {
					t.Errorf("Check during reloads = %v", a)
					return
				}
				if a := g.Check("хуй").Action; a != rule.Block {
					t.Errorf("Check(хуй) during reloads = %v, want Block", a)
					return
				}
			}
		}()
	}

	var reloaders sync.WaitGroup
	for i := 0; i < 8; i++ {
		reloaders.Add(1)
		go func(i int) {
			defer reloaders.Done()
			for j := 0; j < 20; j++ {
				src.set("v", zuk(variant(i+j)))
				if err := g.Reload(context.Background()); err != nil {
					t.Errorf("Reload: %v", err)
					return
				}
			}
		}(i)
	}
	reloaders.Wait()
	close(stop)
	checkers.Wait()

	src.mu.Lock()
	want := src.rules[0].Action
	src.mu.Unlock()
	expectAction(t, g, "зюк", want)
}

func TestRunReloadsOnVersionChange(t *testing.T) {
	const interval = 10 * time.Millisecond
	src := newStub("s", zuk(rule.Block))
	g := newGuard(t, nickguard.WithSources(versioned{src}), nickguard.WithPollInterval(interval))
	reload(t, g)
	startRun(t, g)

	// An unchanged version does not load the source again.
	time.Sleep(5 * interval)
	if n := src.loads.Load(); n != 1 {
		t.Fatalf("source loaded %d times with an unchanged version, want 1", n)
	}

	src.set("2", zuk(rule.Review))
	changed := time.Now()
	// The source is polled every 10 ms, so the change normally shows within
	// two intervals; the deadline is generous for a busy machine.
	eventually(t, 5*time.Second, "the new version to take effect", func() bool {
		return g.Check("зюк").Action == rule.Review
	})
	t.Logf("picked up after %v", time.Since(changed))
}

func TestRunPollerIntervalFallsBack(t *testing.T) {
	src := newStub("s", zuk(rule.Block))
	g := newGuard(t,
		nickguard.WithSources(polled{versioned: versioned{src}, interval: 0}),
		nickguard.WithPollInterval(10*time.Millisecond),
	)
	startRun(t, g)
	eventually(t, 5*time.Second, "the first load", func() bool { return g.Check("зюк").Action == rule.Block })
	src.set("2", zuk(rule.Review))
	eventually(t, 5*time.Second, "the new version", func() bool { return g.Check("зюк").Action == rule.Review })
}

func TestRunPollsPlainSource(t *testing.T) {
	src := newStub("s", zuk(rule.Block))
	g := newGuard(t, nickguard.WithSources(src), nickguard.WithPollInterval(10*time.Millisecond))
	startRun(t, g)
	eventually(t, 5*time.Second, "the first load", func() bool { return g.Check("зюк").Action == rule.Block })
	src.set("2", zuk(rule.Review))
	eventually(t, 5*time.Second, "the new rules", func() bool { return g.Check("зюк").Action == rule.Review })
}

func TestRunReloadsOnNotify(t *testing.T) {
	src := newStub("s", zuk(rule.Block))
	n := notifying{stubSource: src, events: make(chan struct{}, 1)}
	g := newGuard(t, nickguard.WithSources(n), nickguard.WithPollInterval(time.Hour))
	startRun(t, g)
	// A Notifier without a version is loaded once when Run starts.
	eventually(t, 5*time.Second, "the first load", func() bool { return g.Check("зюк").Action == rule.Block })
	loads := src.loads.Load()

	src.set("2", zuk(rule.Review))
	n.events <- struct{}{}
	// Reloads started by Run are a second apart when the sources poll
	// slower than that.
	eventually(t, 5*time.Second, "the reload after the event", func() bool {
		return g.Check("зюк").Action == rule.Review
	})
	if got := src.loads.Load(); got != loads+1 {
		t.Fatalf("source loaded %d times after one event, want %d", got, loads+1)
	}
}

// The pause between reloads only separates consecutive reloads: the first
// event after a quiet period reloads at once.
func TestRunFirstEventAfterQuietReloadsAtOnce(t *testing.T) {
	src := newStub("s", zuk(rule.Block))
	n := notifying{stubSource: src, events: make(chan struct{}, 1)}
	// Polling every hour makes the pause between reloads a full second.
	g := newGuard(t, nickguard.WithSources(n), nickguard.WithPollInterval(time.Hour))
	startRun(t, g)
	eventually(t, 5*time.Second, "the first load", func() bool { return g.Check("зюк").Action == rule.Block })

	time.Sleep(1500 * time.Millisecond) // longer than the pause
	src.set("2", zuk(rule.Review))
	sent := time.Now()
	n.events <- struct{}{}
	eventually(t, 5*time.Second, "the reload after the event", func() bool {
		return g.Check("зюк").Action == rule.Review
	})
	// Waiting out the pause again would take a full second.
	if d := time.Since(sent); d >= 900*time.Millisecond {
		t.Fatalf("reload took %v after a quiet period, want no pause", d)
	}
}

func TestRunStopsAllGoroutines(t *testing.T) {
	before := runtime.NumGoroutine()

	blocking := newStub("blocking")
	entered := make(chan struct{}, 1)
	blocking.setBlock(make(chan struct{}), entered) // never released
	n := notifying{stubSource: newStub("n"), events: make(chan struct{}, 1)}
	g := newGuard(t,
		nickguard.WithSources(versioned{newStub("v")}, n, blocking),
		nickguard.WithPollInterval(5*time.Millisecond),
	)
	stop := startRun(t, g)
	<-entered // Run is inside Reload, waiting for the blocking source
	if err := stop(); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run returned %v, want context.Canceled", err)
	}
	eventually(t, 5*time.Second, "the goroutines of Run to stop", func() bool {
		return runtime.NumGoroutine() <= before
	})
}

func TestRunWithoutSourcesBlocks(t *testing.T) {
	g := newGuard(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := g.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Run returned %v, want context.DeadlineExceeded", err)
	}
}

// A source's rules replace the built-in rules with the same canonical key:
// a pattern in another case or with surrounding spaces, or a locale with
// spaces, still names the built-in rule.
func TestSourceRuleKeyIsCanonical(t *testing.T) {
	src := newStub("s",
		rule.Rule{Pattern: "Fuck", Action: rule.Off, Match: rule.Contains, Locale: "en"},
		rule.Rule{Pattern: "shit ", Action: rule.Off, Match: rule.Token, Locale: " en"},
		rule.Rule{Pattern: "Cunt", Action: rule.Review, Match: rule.Token, Category: "sexual", Locale: "en"},
	)
	g, err := nickguard.New(nickguard.WithPacks(en.Pack()), nickguard.WithSources(src))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	expectAction(t, g, "fuck", rule.None)
	expectAction(t, g, "shit", rule.None)
	d := expectAction(t, g, "cunt", rule.Review)
	if len(d.Findings) != 1 {
		t.Errorf("Check(%q): want one finding, got %+v", "cunt", d.Findings)
	}
}
