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
// matches of different views into the first one. Masked letters are
// matched by a separate pass (see wildcard.go) after the ordinary one.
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
	found, allows = s.matchMasked(texts, found, allows)
	found = s.matchSkeleton(texts, found)
	return dedup(allowed(found, allows))
}

// accept checks an occurrence of e at folded runes [start, end) of t and
// returns its span in original runes.
func (s *Set) accept(e *Entry, t *normalize.Text, start, end int) (Span, bool) {
	if start < 0 || end > len(t.Runes) || end-start != len(e.Runes) || end <= start {
		return Span{}, false
	}
	last := end - 1
	m := e.Rule.Match

	if m == rule.Exact {
		for k := start; k < end; k++ {
			if t.Run[k] < e.Run[k-start] {
				return Span{}, false
			}
		}
		return Span{Start: t.Start[start], End: t.End[last]}, true
	}

	// A run at an edge of the occurrence may continue across separators
	// into a neighbouring word ("анал_лох", "a_s_s_sucker"). The first run
	// uses only its fewest trailing pieces that hold the repeats the
	// pattern needs, the last run its fewest leading pieces. A single-run
	// occurrence uses the fewest leading pieces of its run.
	var firstLo, lastHi int // piece range [firstLo, ...) of the first run, [..., lastHi) of the last
	if start == last {
		firstLo = t.PieceOff[start]
		lastHi = leadingPieces(t, start, e.Run[0])
		if lastHi < 0 {
			return Span{}, false
		}
	} else {
		firstLo = trailingPieces(t, start, e.Run[0])
		lastHi = leadingPieces(t, last, e.Run[len(e.Run)-1])
		if firstLo < 0 || lastHi < 0 {
			return Span{}, false
		}
		for k := start + 1; k < last; k++ {
			if t.Run[k] < e.Run[k-start] {
				return Span{}, false
			}
		}
	}

	sp := Span{Start: t.PieceStart[firstLo], End: t.PieceEnd[lastHi-1]}
	for k := start + 1; k < last; k++ {
		sp.Start = min(sp.Start, t.Start[k])
		sp.End = max(sp.End, t.End[k])
	}
	if m == rule.Contains {
		return sp, true
	}

	if !spelledOut(t, start, end, firstLo, lastHi) {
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

// trailingPieces returns the index of the first of the fewest trailing
// pieces of run i whose repeats sum to at least need, or -1 if the whole
// run has fewer repeats.
func trailingPieces(t *normalize.Text, i, need int) int {
	lo, hi := t.PieceOff[i], t.PieceOff[i]+t.PieceNum[i]
	sum := 0
	for k := hi - 1; k >= lo; k-- {
		if sum += t.PieceRun[k]; sum >= need {
			return k
		}
	}
	return -1
}

// leadingPieces returns one past the index of the last of the fewest
// leading pieces of run i whose repeats sum to at least need, or -1 if the
// whole run has fewer repeats.
func leadingPieces(t *normalize.Text, i, need int) int {
	lo, hi := t.PieceOff[i], t.PieceOff[i]+t.PieceNum[i]
	sum := 0
	for k := lo; k < hi; k++ {
		if sum += t.PieceRun[k]; sum >= need {
			return k + 1
		}
	}
	return -1
}

// spelledOut reports whether the occurrence [start, end) of t either has
// no separators inside or is spelled out letter by letter: every piece
// between separators is one letter, possibly repeated ("a_ss", "м_уу_д_а_к").
// The pieces of a run are always one repeated letter, so the occurrence is
// spelled out when a separator stands between every two of its runs. The
// first run uses the pieces from firstLo on, the last run the pieces before
// lastHi.
func spelledOut(t *normalize.Text, start, end, firstLo, lastHi int) bool {
	last := end - 1
	if start == last {
		// One run: its pieces are all the same letter.
		return true
	}
	seps := false
	for k := start; k < end && !seps; k++ {
		var used int
		switch k {
		case start:
			used = t.PieceOff[k] + t.PieceNum[k] - firstLo
		case last:
			used = lastHi - t.PieceOff[k]
		default:
			used = t.PieceNum[k]
		}
		seps = used > 1 || (k > start && t.SepBefore[k])
	}
	if !seps {
		return true
	}
	for k := start + 1; k < end; k++ {
		if !t.SepBefore[k] {
			return false
		}
	}
	return true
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
// letter and the other a number, when the earlier of the two in the
// nickname is lower case and the later upper case (on either edge), or
// when both are letters of different scripts.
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
		first, second := out, in // left edge: outside comes first
		if outside > inside {
			first, second = in, out
		}
		if unicode.IsLower(first) && unicode.IsUpper(second) {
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
