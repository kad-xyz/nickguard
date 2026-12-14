package nickguard_test

import (
	"slices"
	"testing"
	"unicode/utf8"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/lang/ru"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// builtinPacks returns fresh copies of both built-in packs.
func builtinPacks() []nickguard.Pack {
	return []nickguard.Pack{ru.Pack(), en.Pack()}
}

// strong reports whether an action stops a nickname on its own, so that an
// ALLOW rule lifting it would open a bypass.
func strong(a rule.Action) bool {
	return a == rule.Block || a == rule.Reserved
}

// TestAllowFoldsToNoBadWord checks that no ALLOW pattern of the built-in
// packs folds, in any view of either pack, to the same string as a Block or
// Reserved pattern: such an ALLOW rule would switch the bad word off.
func TestAllowFoldsToNoBadWord(t *testing.T) {
	packs := builtinPacks()
	o := normalize.DefaultOptions()
	for _, vp := range packs {
		for i := range vp.Language.Views {
			v := &vp.Language.Views[i]
			bad := make(map[string]string)
			for _, p := range packs {
				for _, r := range p.Rules {
					if strong(r.Action) {
						bad[string(normalize.Fold(r.Pattern, vp.Language, v, o).Runes)] = r.Pattern
					}
				}
			}
			for _, p := range packs {
				for _, r := range p.Rules {
					if r.Action != rule.Allow {
						continue
					}
					folded := string(normalize.Fold(r.Pattern, vp.Language, v, o).Runes)
					if b, ok := bad[folded]; ok {
						t.Errorf("view %s/%s: ALLOW %q (%s) folds to %q like the bad word %q",
							vp.Name, v.Name, r.Pattern, p.Name, folded, b)
					}
				}
			}
		}
	}
}

// TestAllowCoversNoWholeBadWord checks every ALLOW rule of the built-in
// packs: with the rule taken out and every category on, its own pattern may
// be Block or Reserved only through matches strictly shorter than the
// pattern. A match as long as the ALLOW span means the rule hides the bad
// word itself rather than a longer ordinary word around it.
func TestAllowCoversNoWholeBadWord(t *testing.T) {
	packs := builtinPacks()
	for pi, p := range packs {
		for ri, r := range p.Rules {
			if r.Action != rule.Allow {
				continue
			}
			trimmed := builtinPacks()
			trimmed[pi].Rules = slices.Delete(trimmed[pi].Rules, ri, ri+1)
			g, err := nickguard.New(nickguard.WithPacks(trimmed...), nickguard.WithCategories("*"))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			n := utf8.RuneCountInString(r.Pattern)
			for _, f := range g.Check(r.Pattern).Findings {
				if f.Rule != nil && strong(f.Action) && f.Span.End-f.Span.Start >= n {
					t.Errorf("ALLOW %q (%s) covers the whole %s match of %q", r.Pattern, p.Name, f.Action, f.Rule.Pattern)
				}
			}
		}
	}
}
