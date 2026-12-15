package compile

import (
	"sort"

	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// Masked letters
//
// A '*' or '?' inside a word of a nickname stands for exactly one letter;
// normalize marks such runes in Text.Wild and never merges them. The masked
// pass runs only when a folded text has a masked rune. It looks for rules in
// windows of the folded nickname that contain masked runes:
//
//   - number codes ("228") take no part: a mask stands for a letter;
//   - only Block rules (by effective action) decide; Allow rules take part
//     too, so that an allow-listed word with a mask in it ("sc*nthorpe")
//     still suppresses the matches inside it;
//   - the folded pattern has at least minMaskedLen runes;
//   - at most half of the pattern runes are masked;
//   - a masked rune stands for one pattern rune whose run is 1. A doubled
//     pattern letter ("ss" in "asshole") cannot be masked, neither wholly
//     ("a**hole", "a*hole") nor partly ("as*hole"); the letters around it
//     can ("ass*ole");
//   - the first and the last rune of the window are unmasked letters, so the
//     masks lie strictly inside the match ("f**k" matches, "fuc*" does not);
//   - everything else is checked by accept, as in the ordinary pass: match
//     mode, word boundaries on original runes, runs of the unmasked letters.
//
// Work bound: each window is enumerated once, from the first masked rune it
// contains, only for the pattern lengths present in the index, and is looked
// up by (length, first rune, last rune). Runes of a run of masks after the
// first cost O(1). The pass stops after maskBudget window lookups plus
// entry checks, summed over all views of one Match call, so its cost is at
// most O(n * lengths) for the scan plus a constant.
//
// Limits, by design:
//
//   - masks only inside a match: "fuc*x" and "x*uck" are not caught as
//     "fuck";
//   - a doubled pattern letter is never masked: "a**hole" is not caught as
//     "asshole";
//   - the work budget: once maskBudget is spent, the rest of the nickname is
//     not searched for masked matches, so a very long nickname full of masks
//     may hide a match near its end.

const (
	// minMaskedLen is the minimum folded pattern length for the masked pass.
	minMaskedLen = 4
	// maskBudget bounds the window lookups and entry checks of one Match.
	maskBudget = 1 << 15
)

// maskKey selects the entries that a window of the folded nickname may
// match: the window length and its first and last runes.
type maskKey struct {
	n           int
	first, last rune
}

// maskIndex lists the entries of a view that take part in the masked pass.
type maskIndex struct {
	lens  []int             // distinct folded lengths, ascending
	byKey map[maskKey][]int // entry indices
}

// indexMasked builds the masked-pass index of the view.
func (v *View) indexMasked() {
	idx := maskIndex{byKey: map[maskKey][]int{}}
	seen := map[int]bool{}
	for ei := range v.Entries {
		e := &v.Entries[ei]
		n := len(e.Runes)
		if n < minMaskedLen || e.Code || (e.Action != rule.Block && e.Action != rule.Allow) || !maskable(e) {
			continue
		}
		k := maskKey{n: n, first: e.Runes[0], last: e.Runes[n-1]}
		idx.byKey[k] = append(idx.byKey[k], ei)
		if !seen[n] {
			seen[n] = true
			idx.lens = append(idx.lens, n)
		}
	}
	sort.Ints(idx.lens)
	v.masked = idx
}

// maskable reports whether some inner rune of the pattern of e can be
// masked: a single letter that is neither the first nor the last rune.
func maskable(e *Entry) bool {
	for k := 1; k < len(e.Runes)-1; k++ {
		if e.Run[k] == 1 {
			return true
		}
	}
	return false
}

// matchMasked runs the masked pass over the texts of scans, which must come
// from Fold, and appends its deciding matches to found and its allow spans
// to allows.
func (s *Set) matchMasked(scans []scan, found []Match, allows []Span) ([]Match, []Span) {
	budget := maskBudget
	for vi := range scans {
		if budget <= 0 {
			break
		}
		if len(s.Views[vi].masked.lens) == 0 {
			continue
		}
		found, allows = s.matchMaskedView(vi, &scans[vi], found, allows, &budget)
	}
	return found, allows
}

// matchMaskedView runs the masked pass over the text of view vi.
func (s *Set) matchMaskedView(vi int, sc *scan, found []Match, allows []Span, budget *int) ([]Match, []Span) {
	v := &s.Views[vi]
	t := sc.t
	n := len(t.Runes)
	if len(t.Wild) != n {
		return found, allows
	}
	prev := -1 // the last masked rune before w
	for w := 0; w < n; w++ {
		if !t.Wild[w] {
			continue
		}
		if prev == w-1 {
			// Every window that contains w and starts on an unmasked rune
			// also contains prev and was enumerated from an earlier mask.
			prev = w
			continue
		}
		for _, l := range v.masked.lens {
			if l > n {
				break
			}
			// Windows [lo, lo+l) that contain w, whose first rune lies
			// after prev (so they hold no earlier mask and start unmasked)
			// and before w, and whose last rune lies after w.
			lo := max(w-l+2, prev+1, 0)
			hi := min(w-1, n-l)
			for start := lo; start <= hi; start++ {
				if *budget <= 0 {
					return found, allows
				}
				*budget--
				end := start + l
				if t.Wild[end-1] {
					continue
				}
				for _, ei := range v.masked.byKey[maskKey{n: l, first: t.Runes[start], last: t.Runes[end-1]}] {
					*budget--
					e := &v.Entries[ei]
					if !maskedFits(e, t, start) {
						continue
					}
					if e.Rule.Match == rule.Exact && (start != 0 || end != n) {
						continue
					}
					sp, ok := s.accept(e, sc, start, end)
					if !ok {
						continue
					}
					if e.Action == rule.Allow {
						allows = append(allows, sp)
						continue
					}
					found = append(found, Match{Entry: e, View: vi, Span: sp})
				}
			}
		}
		prev = w
	}
	return found, allows
}

// maskedFits reports whether the window of t that starts at start spells
// the pattern of e, a masked rune standing for a single pattern letter, and
// at most half of the pattern runes are masked. The window must lie in t.
func maskedFits(e *Entry, t *normalize.Text, start int) bool {
	masked := 0
	for k, r := range e.Runes {
		i := start + k
		if t.Wild[i] {
			if e.Run[k] != 1 {
				return false
			}
			masked++
			continue
		}
		if t.Runes[i] != r {
			return false
		}
	}
	return masked > 0 && 2*masked <= len(e.Runes)
}
