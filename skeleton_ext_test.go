package nickguard_test

import (
	"testing"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/ru"
	"github.com/kad-xyz/nickguard/rule"
)

// The Russian pack reserves "бот" (EXACT RESERVED). A Greek omicron in
// place of the Cyrillic "о" is caught only by the lookalike key.
func TestSkeletonReservedRussianPack(t *testing.T) {
	g, err := nickguard.New(nickguard.WithPacks(ru.Pack()))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	d := g.Check("б\u03BFт")
	if d.Action != rule.Reserved {
		t.Fatalf("Check(%q).Action = %v, want %v; findings %+v", "б\u03BFт", d.Action, rule.Reserved, d.Findings)
	}
	found := false
	for _, f := range d.Findings {
		if f.Rule != nil && f.Rule.Pattern == "бот" && f.View == "skeleton" {
			found = true
		}
	}
	if !found {
		t.Errorf("Check(%q) findings = %+v, want a lookalike match of бот", "б\u03BFт", d.Findings)
	}

	if d := g.Check("ботаник"); d.Action == rule.Reserved {
		t.Errorf("Check(%q).Action = %v, want not Reserved", "ботаник", d.Action)
	}
}
