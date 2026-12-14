package nickguard_test

import (
	"context"
	"fmt"
	"testing"
	"unicode/utf8"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/lang/ru"
	"github.com/kad-xyz/nickguard/rule"
)

// benchNicks are clean nicknames by length in runes: clean nicknames run
// every view to the end, which is the common and the slowest case.
var benchNicks = map[int][]string{
	8: {
		"NightOwl",
		"Vasya_88",
		"дракон77",
		"Kot_Max1",
	},
	32: {
		"TheQuickBrownFox_jumps_over_lazy",
		"Быстрая_рыжая_лиса_прыгает_через",
		"silent.river.under.an.old.bridge",
		"Сергей_Petrov_1987_official_fan_",
	},
}

// benchSink keeps results alive so the compiler cannot drop the calls.
var benchSink rule.Action

// benchGuard builds a guard or stops the benchmark.
func benchGuard(b *testing.B, opts ...nickguard.Option) *nickguard.Guard {
	b.Helper()
	g, err := nickguard.New(opts...)
	if err != nil {
		b.Fatalf("New: %v", err)
	}
	return g
}

// benchCheck runs Check over nicks, one nickname per iteration.
func benchCheck(b *testing.B, g *nickguard.Guard, nicks []string, runes int) {
	b.Helper()
	for _, n := range nicks {
		if c := utf8.RuneCountInString(n); c != runes {
			b.Fatalf("nickname %q has %d runes, want %d", n, c, runes)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		benchSink = g.Check(nicks[i%len(nicks)]).Action
	}
}

// BenchmarkCheck checks nicknames of 8 and 32 runes with both built-in
// packs and every category enabled.
func BenchmarkCheck(b *testing.B) {
	g := benchGuard(b,
		nickguard.WithPacks(ru.Pack(), en.Pack()),
		nickguard.WithCategories("*"),
	)
	for _, runes := range []int{8, 32} {
		b.Run(fmt.Sprintf("runes=%d", runes), func(b *testing.B) {
			benchCheck(b, g, benchNicks[runes], runes)
		})
	}
}

// benchSyntheticRules returns n pseudo-random Latin rules of 5 to 8
// letters, with every match mode except Exact. The sequence is fixed, so
// runs are comparable.
func benchSyntheticRules(n int) []rule.Rule {
	modes := []rule.MatchMode{rule.Token, rule.Contains, rule.Prefix, rule.Suffix}
	x := uint32(2463534242)
	next := func() uint32 { // xorshift32
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		return x
	}
	rules := make([]rule.Rule, 0, n)
	for i := range n {
		p := make([]byte, 5+next()%4)
		for j := range p {
			p[j] = 'a' + byte(next()%26)
		}
		rules = append(rules, rule.Rule{
			Pattern:  string(p),
			Action:   rule.Block,
			Match:    modes[i%len(modes)],
			Category: "synthetic",
			Locale:   "en",
		})
	}
	return rules
}

// BenchmarkCheck10k checks nicknames of 32 runes against 10 000 synthetic
// rules in the English language.
func BenchmarkCheck10k(b *testing.B) {
	p := en.Pack(en.WithoutRules())
	p.Rules = benchSyntheticRules(10000)
	g := benchGuard(b, nickguard.WithPacks(p))
	benchCheck(b, g, benchNicks[32], 32)
}

// benchSource is an in-memory rule source.
type benchSource struct{ rules []rule.Rule }

func (s benchSource) Name() string { return "bench" }

func (s benchSource) Load(context.Context) ([]rule.Rule, error) { return s.rules, nil }

// BenchmarkReload rebuilds the rule set of both built-in packs and a small
// external source.
func BenchmarkReload(b *testing.B) {
	src := benchSource{rules: rule.FromWords(
		[]string{"spamking", "*casino*", "promo*", "*shop", "freecoins"},
		rule.Rule{Action: rule.Block, Category: "advertising"},
	)}
	g := benchGuard(b,
		nickguard.WithPacks(ru.Pack(), en.Pack()),
		nickguard.WithSources(src),
	)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if err := g.Reload(ctx); err != nil {
			b.Fatalf("Reload: %v", err)
		}
	}
}

// benchKeySink keeps the keys alive.
var benchKeySink string

// BenchmarkSkeletonV1 computes the lookalike key of nicknames of 32 runes.
func BenchmarkSkeletonV1(b *testing.B) {
	nicks := benchNicks[32]
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		benchKeySink = nickguard.SkeletonV1(nicks[i%len(nicks)])
	}
}
