package nickguard_test

import (
	"testing"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
)

// Findings of dictionary rules carry CodeRuleMatch, and those found by the
// lookalike key carry the view SkeletonView.
func TestExportedNames(t *testing.T) {
	if nickguard.CodeRuleMatch != "rule.match" || nickguard.SkeletonView != "skeleton" {
		t.Fatalf("CodeRuleMatch = %q, SkeletonView = %q", nickguard.CodeRuleMatch, nickguard.SkeletonView)
	}
	g, err := nickguard.New(nickguard.WithPacks(en.Pack()))
	if err != nil {
		t.Fatal(err)
	}
	d := g.Check("ADMlN")
	if len(d.Findings) != 1 || d.Findings[0].Code != nickguard.CodeRuleMatch || d.Findings[0].View != nickguard.SkeletonView {
		t.Errorf("Check(%q) findings = %+v, want one %s finding of view %s", "ADMlN", d.Findings, nickguard.CodeRuleMatch, nickguard.SkeletonView)
	}
}
