package compile

import (
	"sort"
	"unicode"

	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// Span is a half-open range of runes of the original nickname.
type Span struct{ Start, End int }

// Match is a deciding rule found in a nickname.
type Match struct {
	Entry *Entry
	View  int // index into Set.Views
	Span  Span
}

// Fold folds nick once for every view of the set, in the order of Views.
func (s *Set) Fold(nick string) []normalize.Text {
	texts := make([]normalize.Text, len(s.Views))
	for i := range s.Views {
		v := &s.Views[i]
		texts[i] = normalize.Fold(nick, v.Language, v.View, s.Options)
	}
	return texts
}

// Match finds the deciding rules in texts, which must come from Fold. It
// checks match modes, word boundaries and repeat runs, drops matches that
// lie inside an Allow match of any view, and merges equal (rule, span)
// matches of different views into the first one.
func (s *Set) Match(texts []normalize.Text) []Match {
	var found []Match
	var allows []Span
	for vi := range s.Views {
		if vi >= len(texts) {
			break
		}
		v := &s.Views[vi]
		t := &texts[vi]
		if len(t.Runes) == 0 {
			continue
		}
		try := func(ei, start, end int) {
			e := &v.Entries[ei]
			sp, ok := s.accept(e, t, start, end)
			if !ok {
				return
			}
			if e.Action == rule.Allow {
				allows = append(allows, sp)
				return
			}
			found = append(found, Match{Entry: e, View: vi, Span: sp})
		}
		if len(v.exact) > 0 {
			for _, ei := range v.exact[string(t.Runes)] {
				try(ei, 0, len(t.Runes))
			}
		}
		v.auto.Find(t.Runes, func(p, start, end int) bool {
			for _, ei := range v.groups[p] {
				try(ei, start, end)
			}
			return true
		})
	}
	return dedup(allowed(found, allows))
}

// accept checks an occurrence of e at folded runes [start, end) of t and
// returns its span in original runes.
func (s *Set) accept(e *Entry, t *normalize.Text, start, end int) (Span, bool) {
	if start < 0 || end > len(t.Runes) || end-start != len(e.Runes) || end <= start {
		return Span{}, false
	}
	for k, need := range e.Run {
		if t.Run[start+k] < need {
			return Span{}, false
		}
	}
	sp := Span{Start: t.Start[start], End: t.End[start]}
	for k := start + 1; k < end; k++ {
		sp.Start = min(sp.Start, t.Start[k])
		sp.End = max(sp.End, t.End[k])
	}

	m := e.Rule.Match
	if m == rule.Contains || m == rule.Exact {
		return sp, true
	}
	if !singleRunePieces(t.SepBefore, start, end) {
		return Span{}, false
	}
	if m != rule.Suffix && !isBoundary(t.Orig, sp.Start, s.before(t.Orig, sp.Start)) {
		return Span{}, false
	}
	if m != rule.Prefix && !isBoundary(t.Orig, sp.End-1, s.after(t.Orig, sp.End)) {
		return Span{}, false
	}
	return sp, true
}

// singleRunePieces reports whether the occurrence [start, end) either has
// no separators inside or is split by separators into single folded runes.
func singleRunePieces(sepBefore []bool, start, end int) bool {
	seps := 0
	for k := start + 1; k < end; k++ {
		if sepBefore[k] {
			seps++
		}
	}
	return seps == 0 || seps == end-start-1
}

// before returns the index of the original rune that precedes i, skipping
// invisible characters when normalization drops them.
func (s *Set) before(orig []rune, i int) int {
	j := i - 1
	if s.Options.StripInvisible {
		for j >= 0 && normalize.IsInvisible(orig[j]) {
			j--
		}
	}
	return j
}

// after returns the index of the first original rune at or after i,
// skipping invisible characters when normalization drops them.
func (s *Set) after(orig []rune, i int) int {
	j := i
	if s.Options.StripInvisible {
		for j < len(orig) && normalize.IsInvisible(orig[j]) {
			j++
		}
	}
	return j
}

// isBoundary reports whether a word boundary lies between the original
// runes at inside (the edge rune of an occurrence) and outside (its
// neighbour beyond the occurrence). It is a boundary when outside is past
// either end of the nickname or is not a letter or number, when one is a
// letter and the other a number, when outside is lower case and inside
// upper case, or when both are letters of different scripts.
func isBoundary(orig []rune, inside, outside int) bool {
	if outside < 0 || outside >= len(orig) || inside < 0 || inside >= len(orig) {
		return true
	}
	in, out := orig[inside], orig[outside]
	outL, outN := unicode.IsLetter(out), unicode.IsNumber(out)
	if !outL && !outN {
		return true
	}
	inL, inN := unicode.IsLetter(in), unicode.IsNumber(in)
	if (inL && outN) || (inN && outL) {
		return true
	}
	if inL && outL {
		if unicode.IsLower(out) && unicode.IsUpper(in) {
			return true
		}
		if script(in) != script(out) {
			return true
		}
	}
	return false
}

// frequentScripts are tried first when looking up the script of a letter.
var frequentScripts = []*unicode.RangeTable{unicode.Latin, unicode.Cyrillic, unicode.Greek}

// script returns the Unicode script table of r, or nil if r has none.
func script(r rune) *unicode.RangeTable {
	for _, t := range frequentScripts {
		if unicode.Is(t, r) {
			return t
		}
	}
	for _, t := range unicode.Scripts {
		if unicode.Is(t, r) {
			return t
		}
	}
	return nil
}

// allowed drops the matches whose span lies inside some allow span.
func allowed(found []Match, allows []Span) []Match {
	if len(allows) == 0 || len(found) == 0 {
		return found
	}
	sort.Slice(allows, func(i, j int) bool { return allows[i].Start < allows[j].Start })
	// maxEnd[i] is the largest End among allows[:i+1].
	maxEnd := make([]int, len(allows))
	for i, a := range allows {
		maxEnd[i] = a.End
		if i > 0 && maxEnd[i-1] > a.End {
			maxEnd[i] = maxEnd[i-1]
		}
	}
	out := found[:0]
	for _, m := range found {
		// Allows that start at or before the match; one of them covers it
		// if the furthest end reaches the end of the match.
		k := sort.Search(len(allows), func(i int) bool { return allows[i].Start > m.Span.Start })
		if k > 0 && maxEnd[k-1] >= m.Span.End {
			continue
		}
		out = append(out, m)
	}
	return out
}

// dedup keeps the first match of every (rule, span) pair.
func dedup(found []Match) []Match {
	if len(found) < 2 {
		return found
	}
	type key struct {
		r  *rule.Rule
		sp Span
	}
	seen := make(map[key]struct{}, len(found))
	out := found[:0]
	for _, m := range found {
		k := key{m.Entry.Rule, m.Span}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, m)
	}
	return out
}
