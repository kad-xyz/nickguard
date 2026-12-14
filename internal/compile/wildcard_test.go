package compile

import (
	"strings"
	"testing"
	"time"

	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

func maskedRules() []rule.Rule {
	return []rule.Rule{
		{Pattern: "fuck", Action: rule.Block, Match: rule.Token},
		{Pattern: "bitch", Action: rule.Block, Match: rule.Contains},
		{Pattern: "shit", Action: rule.Review, Match: rule.Token},
		{Pattern: "ass", Action: rule.Block, Match: rule.Token},
	}
}

// blocked reports whether some match has the effective action Block.
func blocked(ms []Match) bool {
	for _, m := range ms {
		if m.Entry.Action == rule.Block {
			return true
		}
	}
	return false
}

func TestMatchMasked(t *testing.T) {
	s, _ := build(t, maskedRules()...)
	tests := []struct {
		nick string
		want bool
	}{
		{"f*ck", true},
		{"f?ck", true},
		{"fu*k", true},
		{"f**k", true},
		{"b*tch", true},
		{"xx_b?tch_xx", true},
		{"my_f*ck", true},
		{"FU*K", true},
		{"ffuu*k", true},     // unmasked letters may repeat
		{"f***", false},      // trailing masks are separators, not letters
		{"b**ch", true},      // two of five masked
		{"b***h", false},     // three of five masked: more than half
		{"f***k", false},     // one symbol is one letter
		{"f*k", false},       // too few symbols
		{"sh*t", false},      // Review, not Block
		{"a*s", false},       // shorter than 4
		{"xf*ck", false},     // Token: no word boundary before
		{"f*ckx", false},     // Token: no word boundary after
		{"fuc*x", false},     // the mask stands at the edge of the window
		{"****", false},      // masks only
		{"*", false},         // masks only
		{"f_*_ck", false},    // '*' between separators is not a masked letter
		{"f*ck*", true},      // the trailing '*' is a separator
		{"b*tc*", false},     // masks at the edge
		{"g*ck", false},      // wrong unmasked letter
		{"fuck", true},       // the ordinary pass is untouched
		{"bitch_f*ck", true}, // both passes in one nickname
	}
	for _, tt := range tests {
		if got := blocked(match(s, tt.nick)); got != tt.want {
			t.Errorf("%q: blocked = %v, want %v (matches %+v)", tt.nick, got, tt.want, match(s, tt.nick))
		}
	}
}

func TestMatchMaskedSpanAndMerge(t *testing.T) {
	s, _ := build(t, maskedRules()...)
	// "fuck" has no locale, so it is compiled into both views; the masked
	// matches of the two views merge into one.
	m := match(s, "f*ck")
	if len(m) != 1 || m[0].Span != (Span{0, 4}) || m[0].Entry.Rule.Pattern != "fuck" {
		t.Fatalf("f*ck: got %+v", m)
	}
	m = match(s, "xx_b?tch_xx")
	if len(m) != 1 || m[0].Span != (Span{3, 8}) {
		t.Fatalf("xx_b?tch_xx: got %+v", m)
	}
	// An ordinary and a masked occurrence of the same rule stay apart.
	m = match(s, "bitch_b*tch")
	if len(m) != 2 {
		t.Fatalf("bitch_b*tch: want 2 matches, got %+v", m)
	}
}

// A masked rune stands for a single pattern letter only: a doubled letter
// of the pattern cannot be masked, wholly or partly.
func TestMatchMaskedDoubledLetter(t *testing.T) {
	s, _ := build(t, rule.Rule{Pattern: "asshole", Action: rule.Block, Match: rule.Token})
	tests := []struct {
		nick string
		want bool
	}{
		{"asshole", true},
		{"assh*le", true},
		{"ass*ole", true},
		{"a**hole", false},
		{"a*hole", false},
		{"as*hole", false},
		{"a*shole", false},
		{"ash*le", false}, // the unmasked run is too short
	}
	for _, tt := range tests {
		if got := blocked(match(s, tt.nick)); got != tt.want {
			t.Errorf("%q: blocked = %v, want %v", tt.nick, got, tt.want)
		}
	}
}

func TestMatchMaskedRespectsAllow(t *testing.T) {
	s, _ := build(t,
		rule.Rule{Pattern: "cunt", Action: rule.Block, Match: rule.Contains},
		rule.Rule{Pattern: "scunthorpe", Action: rule.Allow, Match: rule.Token},
	)
	if m := match(s, "sc*nthorpe"); len(m) != 0 {
		t.Fatalf("sc*nthorpe: allow must suppress, got %+v", m)
	}
	if m := match(s, "c*nt"); !blocked(m) {
		t.Fatalf("c*nt: want Block, got %+v", m)
	}
}

func TestMatchMaskedEffectiveAction(t *testing.T) {
	s, _ := Build(Config{
		Packs:   []Pack{{Name: "t", Language: testLang}},
		Layers:  [][]rule.Rule{maskedRules()},
		Options: normalize.DefaultOptions(),
		Resolve: func(r *rule.Rule) (rule.Action, bool) {
			if r.Pattern == "fuck" {
				return rule.Review, true
			}
			return r.Action, true
		},
	})
	if m := match(s, "f*ck"); len(m) != 0 {
		t.Fatalf("f*ck: rule resolved to Review must not take part, got %+v", m)
	}
	if m := match(s, "b*tch"); !blocked(m) {
		t.Fatalf("b*tch: want Block, got %+v", m)
	}
}

func TestMatchMaskedViewPolicy(t *testing.T) {
	s, _ := Build(Config{
		Packs: []Pack{{Name: "t", Language: testLang, Policies: map[string]Policy{
			"cyr": {Actions: []rule.Action{rule.Review}},
			"lat": {Actions: []rule.Action{rule.Review}},
		}}},
		Layers:  [][]rule.Rule{maskedRules()},
		Options: normalize.DefaultOptions(),
	})
	if m := match(s, "f*ck"); len(m) != 0 {
		t.Fatalf("f*ck: Block rules are not in the views, got %+v", m)
	}
}

func TestMatchMaskedExact(t *testing.T) {
	s, _ := build(t, rule.Rule{Pattern: "admin", Action: rule.Block, Match: rule.Exact})
	if m := match(s, "ad*in"); !blocked(m) {
		t.Fatalf("ad*in: want Block, got %+v", m)
	}
	if m := match(s, "ad*in_x"); len(m) != 0 {
		t.Fatalf("ad*in_x: Exact needs the whole nickname, got %+v", m)
	}
}

func TestMatchMaskedDisabled(t *testing.T) {
	o := normalize.DefaultOptions()
	o.Wildcards = false
	s, _ := Build(Config{
		Packs:   []Pack{{Name: "t", Language: testLang}},
		Layers:  [][]rule.Rule{maskedRules()},
		Options: o,
	})
	if m := match(s, "f*ck"); len(m) != 0 {
		t.Fatalf("f*ck with Wildcards off: got %+v", m)
	}
}

// Review Focus 3: the masked pass stays fast on long nicknames full of
// masks.
func TestMatchMaskedLong(t *testing.T) {
	s, _ := build(t, maskedRules()...)
	tests := []struct {
		nick string
		want bool
	}{
		{strings.Repeat("a*", 50000), false},
		{"f" + strings.Repeat("*", 100000) + "k", false},
		{strings.Repeat("*", 100002), false},
		{strings.Repeat("f*ck_", 20000), true},
		{strings.Repeat("ab*", 33334), false},
	}
	for _, tt := range tests {
		start := time.Now()
		got := blocked(match(s, tt.nick))
		if el := time.Since(start); el > maskedTimeLimit {
			t.Errorf("%d runes took %v, want under %v", len([]rune(tt.nick)), el, maskedTimeLimit)
		}
		if got != tt.want {
			t.Errorf("%.20q...: blocked = %v, want %v", tt.nick, got, tt.want)
		}
	}
}
