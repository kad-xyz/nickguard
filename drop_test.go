package nickguard_test

import (
	"testing"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/rule"
)

// A rune that a view folds into nothing (the hard sign of the test
// language) does not end a word: a whole-word rule finds the word before it
// and reports it with the rune, while a Contains match keeps its own span.
func TestCheckDroppedRuneAtWordEnd(t *testing.T) {
	g := newGuard(t)
	for nick, want := range map[string]nickguard.Span{
		"мудакъ":      {Start: 0, End: 6},
		"мудакъъ":     {Start: 0, End: 7},
		"мудакъIvan":  {Start: 0, End: 6},
		"м_у_д_а_к_ъ": {Start: 0, End: 11},
		"мудак":       {Start: 0, End: 5},
	} {
		d := g.Check(nick)
		if d.Action != rule.Block || len(d.Findings) != 1 || d.Findings[0].Span != want {
			t.Errorf("Check(%q) = %s with findings %+v, want one BLOCK finding at %v", nick, d.Action, d.Findings, want)
		}
	}
	d := g.Check("хуйъ")
	for _, f := range d.Findings {
		if f.Span != (nickguard.Span{Start: 0, End: 3}) {
			t.Errorf("Check(хуйъ): finding %+v, want span [0,3)", f)
		}
	}
	// A masked word does not step over the dropped rune.
	if d := g.Check("му*акъ"); d.Action != rule.None {
		t.Errorf("Check(му*акъ) = %s, want NONE", d.Action)
	}
}
