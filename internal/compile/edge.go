package compile

import (
	"unicode"

	"github.com/kad-xyz/nickguard/normalize"
)

// scan is one folded text of a Check call together with the data its word
// boundary tests need, computed on first use.
type scan struct {
	t     *normalize.Text
	view  *normalize.View // the view that folded t; nil for none
	edges *edges
}

// class sorts the original runes of a nickname for boundary tests.
type class uint8

const (
	clsOther     class = iota // separator or anything else that ends a word
	clsLetter                 // a real letter
	clsNumber                 // a number the view does not fold
	clsDigitLook              // a digit the view folds into a letter; continues a word
	clsStopLook               // a symbol or word digit the view folds into a letter; ends a word
	clsInvisible              // dropped by normalization; transparent
)

// lookalike reports whether c is a non-letter that the view folds into a
// letter.
func (c class) lookalike() bool { return c == clsDigitLook || c == clsStopLook }

// isWordDigit reports digits that, written next to a word, read as words
// themselves far more often than as letters: 2 "to", 4 "for", 8 "ate".
// Outside a match they end the word even when the view folds them into a
// letter ("fuck4you", "fuck8all").
func isWordDigit(r rune) bool { return r == '2' || r == '4' || r == '8' }

// edges holds, for every original rune, its class, whether a word goes on
// from it in each direction, and the nearest real letter in each direction.
type edges struct {
	class []class
	// goesOn[d][j]: walking from j in direction d (0 left, 1 right) over
	// digit lookalikes and invisible runes reaches a real letter; true for
	// a letter itself.
	goesOn [2][]bool
	// prevLetter[j] is the index of the nearest real letter at or before j,
	// -1 if none; nextLetter[j] the nearest at or after j, len(orig) if none.
	prevLetter, nextLetter []int
}

// edges returns the boundary data of sc, computing it in O(n) on first use.
func (s *Set) edges(sc *scan) *edges {
	if sc.edges != nil {
		return sc.edges
	}
	t := sc.t
	n := len(t.Orig)
	e := &edges{
		class:      make([]class, n),
		prevLetter: make([]int, n),
		nextLetter: make([]int, n),
	}

	// Mark the runes that the view folded into letters, piece by piece.
	folded := make([]bool, n)
	for i, r := range t.Runes {
		if t.Wild[i] || !unicode.IsLetter(r) {
			continue
		}
		for p := t.PieceOff[i]; p < t.PieceOff[i]+t.PieceNum[i]; p++ {
			for j := max(t.PieceStart[p], 0); j < min(t.PieceEnd[p], n); j++ {
				folded[j] = true
			}
		}
	}
	// A collapsed run covers the original runes between its repeats, so an
	// invisible rune or a dropped mark can lie inside a folded range: they
	// are classified before the folded check.
	for j, r := range t.Orig {
		switch {
		case unicode.IsLetter(r):
			e.class[j] = clsLetter
		case s.Options.StripInvisible && normalize.IsInvisible(r):
			e.class[j] = clsInvisible
		case unicode.IsMark(r):
			e.class[j] = clsOther
		case folded[j] && unicode.IsNumber(r) && !isWordDigit(r):
			e.class[j] = clsDigitLook
		case folded[j]:
			e.class[j] = clsStopLook
		case unicode.IsNumber(r):
			e.class[j] = clsNumber
		}
	}

	e.goesOn[0], e.goesOn[1] = make([]bool, n), make([]bool, n)
	for j := 0; j < n; j++ { // leftwards: depends on j-1
		e.goesOn[0][j] = e.continues(j, j-1, e.goesOn[0])
		e.prevLetter[j] = -1
		if e.class[j] == clsLetter {
			e.prevLetter[j] = j
		} else if j > 0 {
			e.prevLetter[j] = e.prevLetter[j-1]
		}
	}
	for j := n - 1; j >= 0; j-- { // rightwards: depends on j+1
		e.goesOn[1][j] = e.continues(j, j+1, e.goesOn[1])
		e.nextLetter[j] = n
		if e.class[j] == clsLetter {
			e.nextLetter[j] = j
		} else if j < n-1 {
			e.nextLetter[j] = e.nextLetter[j+1]
		}
	}
	sc.edges = e
	return e
}

// continues computes goesOn for j from the already computed value of its
// neighbour next in the walking direction.
func (e *edges) continues(j, next int, goesOn []bool) bool {
	switch e.class[j] {
	case clsLetter:
		return true
	case clsDigitLook, clsInvisible:
		return next >= 0 && next < len(goesOn) && goesOn[next]
	default:
		return false
	}
}

// boundary reports whether a word boundary lies at an edge of the match
// span sp, between the original runes inside (the edge rune of the match)
// and outside (its neighbour beyond it). Without lookalikes it is
// isBoundary. A lookalike is a non-letter that the view folds into a
// letter ("1" read as "i", "@" as "a"):
//
//   - inside the match it is a letter;
//   - outside the match it continues the word only through a run of digit
//     lookalikes that reaches a real letter in the same piece ("c1ass",
//     "m4nda1or"); symbol lookalikes, unfolded numbers and word digits end
//     the run ("fuck!you", "fuck12you", "fuck4you"), and a run with no
//     letter beyond reads as a number ("ass1", "fuck007");
//   - case and script are compared between the nearest real letters on the
//     two sides of the edge ("Big4SS", "мудак1abc").
func (s *Set) boundary(sc *scan, sp Span, inside, outside int) bool {
	orig := sc.t.Orig
	if outside < 0 || outside >= len(orig) || inside < 0 || inside >= len(orig) {
		return true
	}
	if unicode.IsLetter(orig[inside]) && unicode.IsLetter(orig[outside]) {
		// Two real letters: no lookalike is involved.
		return isBoundary(orig, inside, outside)
	}
	e := s.edges(sc)
	inCls, outCls := e.class[inside], e.class[outside]
	if !inCls.lookalike() && !outCls.lookalike() {
		return isBoundary(orig, inside, outside)
	}

	right := outside > inside
	// The nearest real letter of the match, from the edge inwards.
	inner := -1
	if right {
		if l := e.prevLetter[inside]; l >= sp.Start {
			inner = l
		}
	} else if l := e.nextLetter[inside]; l < sp.End {
		inner = l
	}

	var outer int // the real letter the word goes on with
	switch {
	case outCls.lookalike():
		d := 0
		if right {
			d = 1
		}
		if outCls != clsDigitLook || !e.goesOn[d][outside] {
			// The word ends here: a number, a symbol or a word digit
			// follows. Two plain numbers stay one word.
			return inCls != clsNumber || !unicode.IsNumber(orig[outside])
		}
		if right {
			outer = e.nextLetter[outside]
		} else {
			outer = e.prevLetter[outside]
		}
	case outCls == clsLetter:
		outer = outside
	default:
		// An inside lookalike against a number or a separator.
		return true
	}
	return inner >= 0 && letterChange(orig, inner, outer)
}

// afterDropped walks from the original rune out, the first one after a
// match, over the runes the view drops ("ь" in lat): such a rune does not
// end the word, so the boundary is looked for after it, and the span then
// takes it in, as the views that keep it report it ("сукаь", "блядь"). A
// match spelled out letter by letter (spelled set) also steps over the
// separators before a dropped rune ("б_л_я_д_ь"). It returns the rune to
// test the boundary against and the last dropped rune, or -1.
func (s *Set) afterDropped(sc *scan, out int, spelled bool) (int, int) {
	orig := sc.t.Orig
	last := -1
	for out < len(orig) {
		k := out
		if spelled {
			for k < len(orig) && !unicode.IsLetter(orig[k]) && !unicode.IsNumber(orig[k]) {
				k++
			}
		}
		if k >= len(orig) || !s.dropped(sc.view, orig[k]) {
			break
		}
		last = k
		out = s.after(orig, k+1)
	}
	return out, last
}

// masked reports whether the occurrence [start, end) of t has a masked
// rune.
func masked(t *normalize.Text, start, end int) bool {
	for k := start; k < end; k++ {
		if t.Wild[k] {
			return true
		}
	}
	return false
}

// dropped reports whether the view v folds the original rune r into
// nothing.
func (s *Set) dropped(v *normalize.View, r rune) bool {
	if v == nil || len(v.Map) == 0 {
		return false
	}
	if s.Options.Lower {
		r = unicode.ToLower(r)
	}
	rep, ok := v.Map[r]
	return ok && rep == ""
}
