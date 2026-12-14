package compile

import (
	"strings"
	"testing"

	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// testSkeleton is a stand-in lookalike key: lower case, "1" as "i",
// separators dropped.
func testSkeleton(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "1", "i"))
	return strings.Map(func(r rune) rune {
		if r == '_' || r == '.' {
			return -1
		}
		return r
	}, s)
}

func buildWithKey(t *testing.T, key func(string) string, rules ...rule.Rule) *Set {
	t.Helper()
	s, _ := Build(Config{
		Packs:    []Pack{{Name: "t", Language: testLang}},
		Layers:   [][]rule.Rule{rules},
		Options:  normalize.DefaultOptions(),
		Skeleton: key,
	})
	return s
}

func TestSkeletonReserved(t *testing.T) {
	reserved := rule.Rule{Pattern: "admin", Action: rule.Reserved, Match: rule.Exact}
	block := rule.Rule{Pattern: "boss", Action: rule.Block, Match: rule.Exact}
	s := buildWithKey(t, testSkeleton, reserved, block)

	ms := match(s, "adm1n")
	if len(ms) != 1 || ms[0].View != -1 || ms[0].Entry.Rule.Pattern != "admin" || ms[0].Entry.Action != rule.Reserved {
		t.Fatalf("adm1n: got %+v, want one lookalike match of admin", ms)
	}
	if ms[0].Span != (Span{Start: 0, End: 5}) {
		t.Errorf("adm1n: span %+v, want {0 5}", ms[0].Span)
	}
	if pack, view := s.ViewName(ms[0]); pack != "" || view != SkeletonView {
		t.Errorf("ViewName = %q, %q; want \"\", %q", pack, view, SkeletonView)
	}

	// Found the ordinary way too: one match, from a view.
	ms = match(s, "Admin")
	if len(ms) != 1 || ms[0].View < 0 {
		t.Fatalf("Admin: got %+v, want one view match", ms)
	}

	// Only Reserved rules are compared by key.
	if ms := match(s, "b0ss"); len(ms) != 0 {
		t.Errorf("b0ss: got %+v, want no matches", ms)
	}
	if ms := match(s, "administrator"); len(ms) != 0 {
		t.Errorf("administrator: got %+v, want no matches", ms)
	}

	// The key pass runs up to SkeletonMaxRunes runes of the nickname.
	pad := func(nick string, n int) string {
		return nick + strings.Repeat("_", n-len(nick))
	}
	if ms := match(s, pad("adm1n", SkeletonMaxRunes)); len(ms) != 1 || ms[0].View != -1 {
		t.Errorf("%d runes: got %+v, want one lookalike match", SkeletonMaxRunes, ms)
	}
	if ms := match(s, pad("adm1n", SkeletonMaxRunes+1)); len(ms) != 0 {
		t.Errorf("%d runes: got %+v, want no lookalike match", SkeletonMaxRunes+1, ms)
	}
	if ms := match(s, pad("admin", SkeletonMaxRunes+1)); len(ms) != 1 || ms[0].View < 0 {
		t.Errorf("%d runes: got %+v, want the ordinary match", SkeletonMaxRunes+1, ms)
	}

	// Without a key function nothing is compared by key.
	s = buildWithKey(t, nil, reserved)
	if ms := match(s, "adm1n"); len(ms) != 0 {
		t.Errorf("no key: got %+v, want no matches", ms)
	}
}
