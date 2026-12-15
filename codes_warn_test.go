package nickguard_test

import (
	"strings"
	"testing"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/rule"
)

// warned reports whether some warning mentions both the pattern and the
// text.
func warned(warnings []string, pattern, text string) bool {
	for _, w := range warnings {
		if strings.Contains(w, `"`+pattern+`"`) && strings.Contains(w, text) {
			return true
		}
	}
	return false
}

// A pattern made only of digits is a number code. With the English pack
// alone no view reads numbers, so the rule enters no view and is reported,
// where v0.1.0 read it as letters ("8008" as "boob").
func TestReloadWarnsNumberCodeWithoutView(t *testing.T) {
	rec := &recorder{}
	src := newStub("s",
		r("8008", rule.Token, rule.Block, "sexual", "en"),
		r("1488", rule.Token, rule.Reserved, "hate", ""),
	)
	g, err := nickguard.New(nickguard.WithPacks(en.Pack()), nickguard.WithSources(src), nickguard.WithOnReload(rec.record))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	reload(t, g)
	info := rec.last(t)
	for _, p := range []string{"8008", "1488"} {
		if !warned(info.Warnings, p, "enters no view") {
			t.Errorf("warnings %q do not report %q entering no view", info.Warnings, p)
		}
	}
	for _, nick := range []string{"8008", "IABB", "ivan1488"} {
		if d := g.Check(nick); len(d.Findings) != 0 && d.Findings[0].Rule != nil && d.Findings[0].Rule.Source == "" {
			t.Errorf("Check(%q) = %+v, want no finding of the codes", nick, d.Findings)
		}
	}
}

// A number code is a whole number: only TOKEN and EXACT keep that meaning,
// so a code with another match mode is refused with a warning.
func TestReloadWarnsNumberCodeMatchMode(t *testing.T) {
	rec := &recorder{}
	pack := numberPack()
	pack.Rules = append(pack.Rules,
		r("420", rule.Contains, rule.Block, "drugs", "n"),
		r("1312", rule.Prefix, rule.Block, "hate", "n"),
		r("1945", rule.Suffix, rule.Block, "hate", "n"),
		r("322", rule.Exact, rule.Block, "drugs", "n"),
	)
	g, err := nickguard.New(nickguard.WithPacks(pack), nickguard.WithOnReload(rec.record))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	info := rec.last(t)
	for _, p := range []string{"420", "1312", "1945"} {
		if !warned(info.Warnings, p, "TOKEN or EXACT") {
			t.Errorf("warnings %q do not refuse %q", info.Warnings, p)
		}
	}
	if warned(info.Warnings, "322", "") {
		t.Errorf("warnings %q mention the EXACT code 322", info.Warnings)
	}
	for _, nick := range []string{"420", "2420", "13120", "1945x"} {
		if d := g.Check(nick); d.Action != rule.None {
			t.Errorf("Check(%q) = %s, want NONE", nick, d.Action)
		}
	}
	expectAction(t, g, "322", rule.Block)
	expectAction(t, g, "ivan322", rule.None)
}
