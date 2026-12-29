package nickguard

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kad-xyz/nickguard/internal/compile"
	"github.com/kad-xyz/nickguard/rule"
)

// Source supplies rules from outside the library: a file, a database, a
// remote service. Its rules form one layer on top of the pack rules.
type Source interface {
	// Name identifies the source in ReloadInfo and in errors.
	Name() string
	// Load returns the current rules of the source. When a pattern repeats
	// with the same key, the later rule wins.
	Load(ctx context.Context) ([]rule.Rule, error)
}

// Versioned is implemented by sources that can tell cheaply whether their
// rules changed. Run polls Version and calls Reload only when it changes.
type Versioned interface {
	Version(ctx context.Context) (string, error)
}

// Notifier is implemented by sources that announce changes. Run calls
// Reload on every event of the channel.
type Notifier interface {
	Notify(ctx context.Context) <-chan struct{}
}

// Poller is implemented by sources that choose their own poll interval. A
// non-positive interval falls back to WithPollInterval.
type Poller interface {
	PollInterval() time.Duration
}

// SourceStatus is the state of one source after a reload.
type SourceStatus struct {
	Name    string
	Rules   int    // rules of the source used in the set
	Err     error  // the load error, if loading failed
	Stale   bool   // loading failed and the last good rules were used
	Version string // version of the rules used; "" when unknown
}

// ReloadInfo describes the result of building a rule set.
type ReloadInfo struct {
	At       time.Time
	Sources  []SourceStatus // in the order of WithSources; nil for the build in New
	Warnings []string       // rules dropped or changed while building the set
	Rules    int            // rules in the built set
	Swapped  bool           // the set replaced the previous one
	Err      error          // what Reload returned
}

const (
	// defaultPollInterval is the poll interval when WithPollInterval is not
	// given.
	defaultPollInterval = 30 * time.Second
	// maxReloadGap is the longest pause Run keeps between two reloads. The
	// pause is shortened to the shortest poll interval of the sources, so
	// fast polling is never slowed down, while a source that fires many
	// events (a flapping database connection) cannot make Run rebuild the
	// set more than once a second.
	maxReloadGap = time.Second
)

// errNotCreated is returned by the methods of a Guard that New did not
// create: the zero value or a nil pointer.
var errNotCreated = errors.New("nickguard: Guard not created by New")

// created reports whether New created g: New stores the first set before
// it returns the Guard.
func (g *Guard) created() bool {
	return g != nil && g.state.Load() != nil
}

// reloader is the reload state of a Guard.
type reloader struct {
	mu    sync.Mutex // serializes reloads
	slots []*sourceSlot
}

// sourceSlot keeps the last good load of one source.
type sourceSlot struct {
	src Source
	// rules is the last good load; guarded by reloader.mu.
	rules []rule.Rule
	// loaded reports that a load has succeeded; read by Run without the lock.
	loaded atomic.Bool
	// version is the version of rules, nil when unknown; read by Run
	// without the lock.
	version atomic.Pointer[string]
}

// setup builds the initial set from the packs and reports it to the
// OnReload handler.
func (g *Guard) setup() error {
	for _, s := range g.cfg.sources {
		g.reload.slots = append(g.reload.slots, &sourceSlot{src: s})
	}
	set, warns, err := build(g.compileConfig(g.packLayers()))
	if err != nil {
		return err
	}
	g.state.Store(&state{set: set})
	if fn := g.cfg.onReload; fn != nil {
		fn(ReloadInfo{At: time.Now(), Warnings: warnStrings(warns), Rules: len(set.Rules), Swapped: true})
	}
	return nil
}

// build compiles a set, turning a panic of the compiler into an error.
func build(c compile.Config) (set *compile.Set, warns []compile.Warning, err error) {
	defer func() {
		if p := recover(); p != nil {
			set, warns, err = nil, nil, fmt.Errorf("nickguard: build rule set: %v", p)
		}
	}()
	set, warns = compile.Build(c)
	return set, warns, nil
}

func warnStrings(ws []compile.Warning) []string {
	if len(ws) == 0 {
		return nil
	}
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.String()
	}
	return out
}

// Reload reads every source, builds a new rule set from the packs and the
// sources and swaps it in. Checks running meanwhile finish on the old set.
//
// A source that fails keeps its last good rules (or none, if it never
// loaded); the set is still rebuilt and swapped, and Reload returns the
// joined errors of the failed sources. If ctx is cancelled during the
// reload, or the set cannot be built, the old set stays in place. Reload is
// safe for concurrent use; reloads run one at a time.
func (g *Guard) Reload(ctx context.Context) error {
	if !g.created() {
		return errNotCreated
	}
	if ctx == nil {
		ctx = context.Background()
	}
	g.reload.mu.Lock()
	defer g.reload.mu.Unlock()
	info := g.reloadLocked(ctx)
	if fn := g.cfg.onReload; fn != nil {
		fn(info)
	}
	return info.Err
}

// loadResult is the result of loading one source during a reload.
type loadResult struct {
	rules   []rule.Rule
	fresh   bool    // rules come from this load
	version *string // version of a fresh load, nil when unknown
}

// reloadLocked does the work of Reload. The caller holds reload.mu.
func (g *Guard) reloadLocked(ctx context.Context) ReloadInfo {
	slots := g.reload.slots
	info := ReloadInfo{At: time.Now(), Sources: make([]SourceStatus, len(slots))}
	results := make([]loadResult, len(slots))
	var errs []error
	for i, s := range slots {
		st := &info.Sources[i]
		st.Name = sourceName(s.src)
		var version *string
		if v, ok := s.src.(Versioned); ok {
			if x, err := sourceVersion(ctx, v); err == nil {
				version = &x
			}
		}
		rules, err := sourceLoad(ctx, s.src)
		if err != nil {
			err = fmt.Errorf("nickguard: source %q: %w", st.Name, err)
			errs = append(errs, err)
			st.Err = err
			results[i] = loadResult{rules: s.rules}
			if s.loaded.Load() {
				st.Stale = true
				st.Rules = len(s.rules)
				if v := s.version.Load(); v != nil {
					st.Version = *v
				}
			}
			continue
		}
		results[i] = loadResult{rules: rules, fresh: true, version: version}
		st.Rules = len(rules)
		if version != nil {
			st.Version = *version
		}
	}
	if err := ctx.Err(); err != nil {
		info.Err = cancelledError(err, errs)
		return info
	}

	layers := g.packLayers()
	for _, r := range results {
		layers = append(layers, r.rules)
	}
	set, warns, err := build(g.compileConfig(layers))
	if err != nil {
		info.Err = errors.Join(append(errs, err)...)
		return info
	}
	// The build does not watch ctx: look again before anything is published.
	if err := ctx.Err(); err != nil {
		info.Err = cancelledError(err, errs)
		return info
	}
	g.state.Store(&state{set: set})
	for i, r := range results {
		if !r.fresh {
			continue
		}
		s := slots[i]
		s.rules = r.rules
		s.version.Store(r.version)
		s.loaded.Store(true)
	}
	info.Warnings = warnStrings(warns)
	info.Rules = len(set.Rules)
	info.Swapped = true
	info.Err = errors.Join(errs...)
	return info
}

// cancelledError reports a reload stopped by the context error err, along
// with the errors of the sources that failed before.
func cancelledError(err error, errs []error) error {
	return errors.Join(fmt.Errorf("nickguard: reload cancelled: %w", err), errors.Join(errs...))
}

// sourceName returns the name of a source; a panic yields a placeholder.
func sourceName(s Source) (name string) {
	defer func() {
		if recover() != nil {
			name = "<invalid source>"
		}
	}()
	return s.Name()
}

// sourceLoad loads a source and copies its rules, turning a panic into an
// error.
func sourceLoad(ctx context.Context, s Source) (rules []rule.Rule, err error) {
	defer func() {
		if p := recover(); p != nil {
			rules, err = nil, fmt.Errorf("load panicked: %v", p)
		}
	}()
	rs, err := s.Load(ctx)
	if err != nil {
		return nil, err
	}
	return append([]rule.Rule(nil), rs...), nil
}

// sourceVersion asks a source for its version, turning a panic into an
// error.
func sourceVersion(ctx context.Context, v Versioned) (version string, err error) {
	defer func() {
		if p := recover(); p != nil {
			version, err = "", fmt.Errorf("version panicked: %v", p)
		}
	}()
	return v.Version(ctx)
}

// pollInterval returns the interval at which Run polls a source.
func (g *Guard) pollInterval(s Source) (d time.Duration) {
	common := g.cfg.pollInterval
	if common <= 0 {
		common = defaultPollInterval
	}
	p, ok := s.(Poller)
	if !ok {
		return common
	}
	defer func() {
		if recover() != nil {
			d = common
		}
	}()
	if d = p.PollInterval(); d <= 0 {
		d = common
	}
	return d
}

// Run keeps the rule set up to date until ctx is cancelled, then returns
// ctx.Err() after every goroutine it started has stopped.
//
// For each source Run does the following:
//   - Versioned: polls Version at the source's PollInterval (or the
//     WithPollInterval interval) and reloads when the version differs from
//     the one of the rules in use, also right after Run starts;
//   - Notifier: reloads on every event; a Notifier that is not Versioned
//     also causes one reload when Run starts, since events sent before
//     listening began are lost;
//   - neither: reloads at every interval, and when Run starts if the source
//     has never loaded.
//
// Requests that arrive while a reload runs are merged into one. Two
// reloads started by Run are at least a second apart, or the shortest poll
// interval of the sources if that is shorter. A failed reload is reported
// to the OnReload handler and retried at the next request. Run may be
// called before or after the first Reload.
func (g *Guard) Run(ctx context.Context) error {
	if !g.created() {
		return errNotCreated
	}
	if ctx == nil {
		ctx = context.Background()
	}
	parent := ctx
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
	}()

	trigger := make(chan struct{}, 1)
	request := func() {
		select {
		case trigger <- struct{}{}:
		default:
		}
	}

	gap := maxReloadGap
	for _, s := range g.reload.slots {
		interval := g.pollInterval(s.src)
		gap = min(gap, interval)
		wg.Add(1)
		go func(s *sourceSlot, interval time.Duration) {
			defer wg.Done()
			watch(ctx, s, interval, request)
		}(s, interval)
	}

	var last time.Time
	for {
		select {
		case <-ctx.Done():
			return parent.Err()
		case <-trigger:
		}
		if !last.IsZero() {
			if wait := gap - time.Since(last); wait > 0 {
				t := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					t.Stop()
					return parent.Err()
				case <-t.C:
				}
			}
		}
		_ = g.Reload(ctx) // the result goes to the OnReload handler
		last = time.Now()
	}
}

// watch asks for reloads of one source until ctx is cancelled.
func watch(ctx context.Context, s *sourceSlot, interval time.Duration, request func()) {
	versioned, isVersioned := s.src.(Versioned)
	notifier, isNotifier := s.src.(Notifier)

	var events <-chan struct{}
	if isNotifier {
		events = sourceNotify(ctx, notifier)
	}
	check := func() {
		if !isVersioned {
			request()
			return
		}
		v, err := sourceVersion(ctx, versioned)
		if err != nil {
			return // a failed poll; the rules in use stay
		}
		if cur := s.version.Load(); cur == nil || *cur != v {
			request()
		}
	}

	switch {
	case isVersioned:
		check()
	case isNotifier:
		request()
	case !s.loaded.Load():
		request()
	}

	var tick <-chan time.Time
	if isVersioned || !isNotifier {
		t := time.NewTicker(interval)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			check()
		case _, ok := <-events:
			if !ok {
				events = nil // a closed channel would spin
				continue
			}
			request()
		}
	}
}

// sourceNotify subscribes to a source, turning a panic into no events.
func sourceNotify(ctx context.Context, n Notifier) (events <-chan struct{}) {
	defer func() {
		if recover() != nil {
			events = nil
		}
	}()
	return n.Notify(ctx)
}
