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
	scans := make([]scan, min(len(texts), len(s.Views)))
	for vi := range scans {
		scans[vi] = scan{t: &texts[vi], view: s.Views[vi].View}
	}
	for vi := range scans {
		v := &s.Views[vi]
		sc := &scans[vi]
		t := sc.t
		if len(t.Runes) == 0 {
			continue
		}
		try := func(ei, start, end int) {
			e := &v.Entries[ei]
			sp, ok := s.accept(e, sc, start, end)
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
	found, allows = s.matchMasked(scans, found, allows)
	found = s.matchSkeleton(texts, found)
	return dedup(allowed(found, allows))
}

// accept checks an occurrence of e at folded runes [start, end) of t and
// returns its span in original runes.
func (s *Set) accept(e *Entry, sc *scan, start, end int) (Span, bool) {
	t := sc.t
	if start < 0 || end > len(t.Runes) || end-start != len(e.Runes) || end <= start {
		return Span{}, false
	}
	last := end - 1
	m := e.Rule.Match
	if e.Code {
		return s.acceptCode(e, sc, start, end, m)
	}

	if m == rule.Exact {
		for k := start; k < end; k++ {
			if t.Run[k] < e.Run[k-start] {
				return Span{}, false
			}
		}
		sp := Span{Start: t.Start[start], End: t.End[last]}
		if numberOnly(t, start, end, t.PieceOff[start], t.PieceOff[last]+t.PieceNum[last], sp) {
			return Span{}, false
		}
		// An exact match is the whole nickname, so a case change inside
		// it leaves it standing as a word.
		if e.Action == rule.Allow &&
			!s.onePiece(t, start, end, t.PieceOff[start], t.PieceOff[last]+t.PieceNum[last], sp) {
			return Span{}, false
		}
		return sp, true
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
	sp = trimRepeats(e, t, start, end, firstLo, lastHi, sp)
	if numberOnly(t, start, end, firstLo, lastHi, sp) {
		return Span{}, false
	}
	if e.Action == rule.Allow && !s.onePiece(t, start, end, firstLo, lastHi, sp) {
		return Span{}, false
	}
	// An allow match with a camelCase junction inside counts only when it
	// stands as a word itself: "mAss" and "TomClAss" keep their allowed
	// word, "TomAss" does not ("o|m" is no boundary). The word is the part
	// scanned for the junction with its same-case end repeats, so "TomMasS"
	// keeps "MasS" and "PeaCockk" keeps "PeaCockk".
	if e.Action == rule.Allow {
		if w, ok := caseChange(e, t, start, end, firstLo, lastHi, sp); ok &&
			(!s.boundary(sc, w, w.Start, s.before(t.Orig, w.Start)) ||
				!s.boundary(sc, w, w.End-1, s.after(t.Orig, w.End))) {
			return Span{}, false
		}
	}
	if m == rule.Contains {
		return sp, true
	}

	// A word broken by separators counts only when spelled out letter by
	// letter, unless split words are on (never for Allow rules).
	if !spelledOut(t, start, end, firstLo, lastHi) && (!s.SplitWords || e.Action == rule.Allow) {
		return Span{}, false
	}
	if m != rule.Suffix && !s.boundary(sc, sp, sp.Start, s.before(t.Orig, sp.Start)) {
		return Span{}, false
	}
	if m != rule.Prefix {
		out, drop := s.after(t.Orig, sp.End), -1
		if !masked(t, start, end) {
			out, drop = s.afterDropped(sc, out, start < last && t.SepBefore[last])
		}
		if !s.boundary(sc, sp, sp.End-1, out) {
			return Span{}, false
		}
		if drop >= 0 {
			sp.End = drop + 1
		}
	}
	return sp, true
}

// acceptCode checks an occurrence [start, end) of the number code e: every
// run of the occurrence is exactly as long as in the pattern, so that no
// digit of the same run stands next to it, and the edges that the match
// mode tests are word boundaries, which a neighbouring digit is not. A code
// split by separators ("14_88") must be made of groups of two digits or
// more and must stand alone: no group of digits next to it across
// separators ("12.14.88", "14_88_1" are other numbers).
func (s *Set) acceptCode(e *Entry, sc *scan, start, end int, m rule.MatchMode) (Span, bool) {
	t := sc.t
	for k := start; k < end; k++ {
		if t.Run[k] != e.Run[k-start] {
			return Span{}, false
		}
	}
	sp := Span{Start: t.Start[start], End: t.End[end-1]}
	if split, ok := s.codeGroups(t.Orig, sp); !ok || split && s.groupNearby(t.Orig, sp) {
		return Span{}, false
	}
	if m == rule.Contains || m == rule.Exact {
		return sp, true
	}
	if m != rule.Suffix && !isBoundary(t.Orig, sp.Start, s.before(t.Orig, sp.Start)) {
		return Span{}, false
	}
	if m != rule.Prefix && !isBoundary(t.Orig, sp.End-1, s.after(t.Orig, sp.End)) {
		return Span{}, false
	}
	return sp, true
}

// codeGroups reports whether the code at span sp of orig is split by
// separators, and whether it is acceptable: unsplit, or split into groups of
// at least two digits. Invisible characters do not split a group.
func (s *Set) codeGroups(orig []rune, sp Span) (split, ok bool) {
	group, groups := 0, 0
	for j := sp.Start; j < sp.End; j++ {
		r := orig[j]
		switch {
		case unicode.IsNumber(r):
			group++
		case s.Options.StripInvisible && normalize.IsInvisible(r):
		default:
			if group > 0 {
				if group < 2 {
					return true, false
				}
				groups++
			}
			group = 0
		}
	}
	if group > 0 {
		if group < 2 {
			return groups > 0, groups == 0
		}
		groups++
	}
	return groups > 1, true
}

// groupNearby reports whether a number stands next to the span sp of orig
// across separators: walking out of the span over runes that are neither
// letters nor numbers reaches a number.
func (s *Set) groupNearby(orig []rune, sp Span) bool {
	j := sp.Start - 1
	for j >= 0 && !unicode.IsLetter(orig[j]) && !unicode.IsNumber(orig[j]) {
		j--
	}
	if j >= 0 && j < sp.Start-1 && unicode.IsNumber(orig[j]) {
		return true
	}
	j = sp.End
	for j < len(orig) && !unicode.IsLetter(orig[j]) && !unicode.IsNumber(orig[j]) {
		j++
	}
	return j < len(orig) && j > sp.End && unicode.IsNumber(orig[j])
}

// onePiece reports whether the occurrence [start, end) of t lies in one
// piece of the nickname, as an allow-listed word must ("m_ass" is no
// "mass", nor is "m_a_s_s"): no separator between its runs, a single piece
// in every run (the first run uses the pieces from firstLo on, the last run
// those before lastHi) and no invisible character inside the span sp.
func (s *Set) onePiece(t *normalize.Text, start, end, firstLo, lastHi int, sp Span) bool {
	last := end - 1
	for k := start; k < end; k++ {
		if k > start && t.SepBefore[k] {
			return false
		}
		lo, hi := t.PieceOff[k], t.PieceOff[k]+t.PieceNum[k]
		if k == start {
			lo = firstLo
		}
		if k == last {
			hi = lastHi
		}
		if hi-lo != 1 {
			return false
		}
	}
	if s.Options.StripInvisible {
		for j := sp.Start; j < sp.End; j++ {
			if normalize.IsInvisible(t.Orig[j]) {
				return false
			}
		}
	}
	return true
}

// caseChange reports whether the occurrence [start, end) of t, with span
// sp, has a lower-case letter followed by an upper-case one inside, and
// returns the part of sp it scans for it. Such a change is the
// camelCase junction that sets a word off ("TomAss"). Real letters are
// compared through lookalikes and other non-letters between them. An edge
// run counts only the repeats the pattern needs next to the rest of the
// word, so the "m" of "Tom" does not join the "Mass" of "TomMass" while the
// extra "m" of "TommAss" stays out and "mA" is a change inside. A
// single-run occurrence has no rest of the word: it scans the last repeats
// its run needs, which is enough to see a change before them. The returned
// part is extended over the extra end repeats in the same case, so that a
// repeated end letter ("PeaCockk") does not cut the word off itself.
func caseChange(e *Entry, t *normalize.Text, start, end, firstLo, lastHi int, sp Span) (Span, bool) {
	last := end - 1
	lo, hi := sp.Start, sp.End
	if p := firstLo; t.PieceEnd[p]-t.PieceStart[p] == t.PieceRun[p] {
		lo = max(lo, t.PieceEnd[p]-e.Run[0])
	}
	if p := lastHi - 1; start != last && t.PieceEnd[p]-t.PieceStart[p] == t.PieceRun[p] {
		hi = min(hi, t.PieceStart[p]+e.Run[len(e.Run)-1])
	}
	prevLower := false
	for j := lo; j < hi; j++ {
		r := t.Orig[j]
		if !unicode.IsLetter(r) {
			continue
		}
		if prevLower && unicode.IsUpper(r) {
			// The word whose edges are tested takes back the extra
			// repeats of its end runs that keep the case of the adjacent
			// scanned letter: "mmAss" and "mAsss" stand whole, while
			// "MmAss" and "mAsSs" stop at "M|m" and "S|s".
			for lo > sp.Start && letterCase(t.Orig[lo-1]) == letterCase(t.Orig[lo]) {
				lo--
			}
			for hi < sp.End && letterCase(t.Orig[hi]) == letterCase(t.Orig[hi-1]) {
				hi++
			}
			return Span{Start: lo, End: hi}, true
		}
		prevLower = unicode.IsLower(r)
	}
	return Span{}, false
}

// letterCase classifies r as upper-case (1), lower-case (2) or caseless (0).
func letterCase(r rune) int {
	switch {
	case unicode.IsUpper(r):
		return 1
	case unicode.IsLower(r):
		return 2
	}
	return 0
}

// trimRepeats leaves out of the span sp the lookalikes at its edges that
// only repeat the adjacent real letter of the same run and are not needed
// for the repeats of the pattern: in "suka4ever" the 4 folds to a and
// collapses into the final a of "suka", but it is not part of the word.
// The trimmed lookalikes are then outside the match for the boundary test
// and are not part of the reported span ("ass5" reports "ass"). A run made
// only of lookalikes ("a55") is kept whole. Only pieces with one original
// rune per folded repeat are trimmed.
func trimRepeats(e *Entry, t *normalize.Text, start, end, firstLo, lastHi int, sp Span) Span {
	last := end - 1
	orig := t.Orig
	// Repeats available in the used pieces of an edge run.
	avail := func(lo, hi int) int {
		n := 0
		for p := lo; p < hi; p++ {
			n += t.PieceRun[p]
		}
		return n
	}
	firstHi := t.PieceOff[start] + t.PieceNum[start]
	lastLo := t.PieceOff[last]
	if start == last {
		firstHi, lastLo = lastHi, firstLo
	}

	cut := 0 // repeats trimmed on the right, shared with the left for a single run
	if p := lastHi - 1; sp.End == t.PieceEnd[p] && t.PieceEnd[p]-t.PieceStart[p] == t.PieceRun[p] {
		ps, pe := t.PieceStart[p], t.PieceEnd[p]
		have, need := avail(lastLo, lastHi), e.Run[len(e.Run)-1]
		k := 0
		for k < pe-ps-1 && !unicode.IsLetter(orig[pe-1-k]) && have-(k+1) >= need {
			k++
		}
		if k > 0 && unicode.IsLetter(orig[pe-1-k]) {
			sp.End -= k
			cut = k
		}
	}
	if p := firstLo; sp.Start == t.PieceStart[p] && t.PieceEnd[p]-t.PieceStart[p] == t.PieceRun[p] {
		ps, pe := t.PieceStart[p], t.PieceEnd[p]
		if start == last && p == lastHi-1 {
			pe -= cut
		}
		have, need := avail(firstLo, firstHi), e.Run[0]
		if start == last {
			have -= cut
		}
		k := 0
		for k < pe-ps-1 && !unicode.IsLetter(orig[ps+k]) && have-(k+1) >= need {
			k++
		}
		if k > 0 && unicode.IsLetter(orig[ps+k]) {
			sp.Start += k
		}
	}
	return sp
}

// numberOnly reports whether the occurrence [start, end) of t, with span
// sp, is made only of digits: every original rune it folds from is a
// number. Such a match is a number ("455", "ivan_455", "Max19455"), not a
// word written with lookalikes, wherever it stands. A letter or a symbol
// lookalike makes it a word ("a55", "@$$", "a_5_5"). Separators between
// the pieces and invisible characters do not count. The first run uses the
// pieces from firstLo on, the last run those before lastHi; only runes
// inside sp count.
func numberOnly(t *normalize.Text, start, end, firstLo, lastHi int, sp Span) bool {
	last := end - 1
	digits := false
	for k := start; k < end; k++ {
		lo, hi := t.PieceOff[k], t.PieceOff[k]+t.PieceNum[k]
		if k == start {
			lo = firstLo
		}
		if k == last {
			hi = lastHi
		}
		for p := lo; p < hi; p++ {
			for j := max(t.PieceStart[p], sp.Start); j < min(t.PieceEnd[p], sp.End); j++ {
				switch r := t.Orig[j]; {
				case unicode.IsNumber(r):
					digits = true
				case normalize.IsInvisible(r):
				default:
					return false
				}
			}
		}
	}
	return digits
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
	return inL && outL && letterChange(orig, inside, outside)
}

// letterChange reports whether a word boundary lies between the letters
// orig[i] and orig[j]: the earlier of the two in the nickname is lower case
// and the later upper case, or they belong to different scripts.
func letterChange(orig []rune, i, j int) bool {
	if j < i {
		i, j = j, i
	}
	a, b := orig[i], orig[j]
	return unicode.IsLower(a) && unicode.IsUpper(b) || script(a) != script(b)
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
