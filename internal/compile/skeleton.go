package compile

import (
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// SkeletonView is the view name of matches found by the lookalike key; the
// View index of such a Match is -1.
const SkeletonView = "skeleton"

// SkeletonMaxRunes is the longest nickname, in runes of the original
// nickname, that is compared by lookalike key. Reserved names are short,
// and a nickname longer than this cannot be a lookalike of one; skipping
// the key keeps long input cheap. The ordinary matching still runs on it.
const SkeletonMaxRunes = 256

// skeletonIndex holds the Reserved rules compared by lookalike key.
type skeletonIndex struct {
	key     func(string) string
	entries []Entry          // Runes holds the key of the pattern
	byKey   map[string][]int // pattern key -> entry indices
}

// buildSkeleton indexes every kept rule declared Reserved by the key of its
// pattern. The key does not depend on views, so the rule takes part even
// where its view policies keep it out, except a number code that Build
// refused; rules whose key is empty are skipped (Build has already warned
// about such patterns where they fold to nothing).
func (s *Set) buildSkeleton(key func(string) string, list []kept) {
	if key == nil {
		return
	}
	idx := skeletonIndex{key: key, byKey: map[string][]int{}}
	for i := range list {
		r := &s.Rules[i]
		if r.Action != rule.Reserved || list[i].refused {
			continue
		}
		k := key(r.Pattern)
		if k == "" {
			continue
		}
		idx.byKey[k] = append(idx.byKey[k], len(idx.entries))
		idx.entries = append(idx.entries, Entry{Rule: r, Action: list[i].action, Runes: []rune(k)})
	}
	if len(idx.entries) > 0 {
		s.skeleton = &idx
	}
}

// matchSkeleton adds a match for every Reserved rule whose pattern key
// equals the key of the whole nickname, unless found already holds a match
// of that rule. The nickname is taken from the original runes of texts, so
// a set without views has no lookalike matches. Nicknames longer than
// SkeletonMaxRunes runes are not compared by key. The span covers the
// nickname from its first to its last folded rune of the first view.
func (s *Set) matchSkeleton(texts []normalize.Text, found []Match) []Match {
	if s.skeleton == nil || len(texts) == 0 {
		return found
	}
	t := &texts[0]
	if len(t.Orig) > SkeletonMaxRunes {
		return found
	}
	ids := s.skeleton.byKey[s.skeleton.key(string(t.Orig))]
	if len(ids) == 0 {
		return found
	}
	sp := Span{Start: 0, End: len(t.Orig)}
	if n := len(t.Runes); n > 0 {
		sp = Span{Start: t.Start[0], End: t.End[n-1]}
	}
next:
	for _, ei := range ids {
		e := &s.skeleton.entries[ei]
		for _, m := range found {
			if m.Entry.Rule == e.Rule {
				continue next
			}
		}
		found = append(found, Match{Entry: e, View: -1, Span: sp})
	}
	return found
}

// ViewName returns the pack and view names of the view index of a Match:
// the rule's locale and SkeletonView for a lookalike match.
func (s *Set) ViewName(m Match) (pack, view string) {
	if m.View < 0 || m.View >= len(s.Views) {
		return m.Entry.Rule.Locale, SkeletonView
	}
	return s.Views[m.View].Pack, s.Views[m.View].Name
}
