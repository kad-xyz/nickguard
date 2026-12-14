package normalize

import (
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Text is a folded string together with a map back to the original runes.
// All per-rune slices have the length of Runes; the piece slices have one
// entry per piece.
//
// With repeat collapsing, a run of equal runes may continue across
// separators: "a_s_s" folds to "as", and the run of "s" consists of two
// pieces, "s" and "s". A piece is a maximal part of a run without
// separators inside. The pieces of the run of Runes[i] are the entries
// PieceOff[i] .. PieceOff[i]+PieceNum[i]-1 of the piece slices, in order.
type Text struct {
	Orig      []rune // the input decoded to runes; invalid bytes become U+FFFD
	Runes     []rune // folded runes without separators
	Start     []int  // Start[i] is the index in Orig of the first original rune behind Runes[i]
	End       []int  // End[i] is one past the last original rune behind Runes[i], collapsed repeats included
	Run       []int  // Run[i] is the number of folded runes merged into Runes[i] by repeat collapsing
	SepBefore []bool // a separator stood between the run of Runes[i-1] and the run of Runes[i]; always false for i == 0
	Wild      []bool // Runes[i] is a masked letter ('*' or '?' inside a word)
	Invalid   bool   // the input contained invalid UTF-8

	PieceOff   []int // PieceOff[i] is the index of the first piece of the run of Runes[i]
	PieceNum   []int // PieceNum[i] is the number of pieces of the run of Runes[i]; 1 if contiguous
	PieceStart []int // per piece: index in Orig of its first original rune
	PieceEnd   []int // per piece: one past its last original rune
	PieceRun   []int // per piece: the number of folded runes merged into it; they sum to Run
}

// item is a rune of the intermediate sequence with the range [s, e) of
// original runes it came from.
type item struct {
	r      rune
	s, e   int
	merged int  // folded runes merged into this one by collapsing, minus one
	wild   bool // masked letter
}

// folder holds the per-call buffers. It is never shared between calls.
type folder struct {
	cur, next []item
	enc, out  []byte
}

// Fold normalizes s for matching. Patterns and nicknames must go through
// the same call. lang and view may be nil, which skips their steps. Fold
// never panics and is safe for concurrent use.
//
// Steps: UTF-8 decoding, NFKC, invisible removal, lower-casing, diacritics
// removal, lang.Fold, view.Map, view.Digraphs, wildcard marking, repeat
// collapsing and separator removal.
func Fold(s string, lang *Language, view *View, o Options) Text {
	var t Text
	t.Orig, t.Invalid = decode(s)

	f := folder{
		cur:  make([]item, len(t.Orig), len(t.Orig)+len(t.Orig)/2+4),
		next: make([]item, 0, len(t.Orig)+len(t.Orig)/2+4),
	}
	for i, r := range t.Orig {
		f.cur[i] = item{r: r, s: i, e: i + 1}
	}

	if o.NFKC {
		f.normalize(norm.NFKC)
	}
	if o.StripInvisible {
		f.filter(IsInvisible)
	}
	if o.Lower {
		f.mapRunes(unicode.ToLower)
	}
	if o.StripDiacritics {
		var alphabet func(rune) bool
		if lang != nil {
			alphabet = lang.Alphabet
		}
		if f.decompose(alphabet) {
			f.normalize(norm.NFC)
		}
	}
	if lang != nil && len(lang.Fold) > 0 {
		f.mapRunes(func(r rune) rune {
			if to, ok := lang.Fold[r]; ok {
				return to
			}
			return r
		})
	}
	if view != nil {
		if len(view.Map) > 0 {
			f.applyMap(view.Map)
		}
		if len(view.Digraphs) > 0 {
			f.applyDigraphs(view.Digraphs)
		}
	}
	if o.Wildcards {
		markWildcards(f.cur)
	}
	if o.CollapseRepeats {
		f.collapse()
	}

	isSep := o.IsSeparator
	if isSep == nil {
		isSep = DefaultSeparator
	}
	t.fill(f.cur, isSep, o.CollapseRepeats)
	return t
}

// decode converts s to runes and reports whether it had invalid bytes.
func decode(s string) ([]rune, bool) {
	runes := make([]rune, 0, utf8.RuneCountInString(s))
	invalid := false
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			invalid = true
		}
		runes = append(runes, r)
		i += size
	}
	return runes, invalid
}

// validRune replaces runes that cannot be encoded with U+FFFD.
func validRune(r rune) rune {
	if utf8.ValidRune(r) {
		return r
	}
	return utf8.RuneError
}

// swap makes the freshly built next sequence current.
func (f *folder) swap() {
	f.cur, f.next = f.next, f.cur[:0]
}

// mapRunes replaces every rune one to one.
func (f *folder) mapRunes(fn func(rune) rune) {
	for i := range f.cur {
		f.cur[i].r = validRune(fn(f.cur[i].r))
	}
}

// filter drops the runes for which drop reports true.
func (f *folder) filter(drop func(rune) bool) {
	out := f.next[:0]
	for _, it := range f.cur {
		if !drop(it.r) {
			out = append(out, it)
		}
	}
	f.next = out
	f.swap()
}

// normalize applies form segment by segment, so that every output rune
// covers exactly the original range of the segment it came from.
func (f *folder) normalize(form norm.Form) {
	f.enc = f.enc[:0]
	for _, it := range f.cur {
		f.enc = utf8.AppendRune(f.enc, it.r)
	}
	if form.IsNormal(f.enc) {
		return
	}

	out := f.next[:0]
	src := f.cur
	pos, j := 0, 0
	for pos < len(f.enc) && j < len(src) {
		n := form.NextBoundary(f.enc[pos:], true)
		if n <= 0 {
			n = len(f.enc) - pos
		}
		// Take whole runes up to the boundary (snapping forward if the
		// boundary were ever inside a rune).
		end, j0 := pos, j
		s, e := src[j].s, src[j].e
		for end < pos+n && j < len(src) {
			end += utf8.RuneLen(src[j].r)
			s, e = min(s, src[j].s), max(e, src[j].e)
			j++
		}
		f.out = form.Append(f.out[:0], f.enc[pos:end]...)
		if j0 == j-1 && len(f.out) == end-pos {
			// A single rune that maps to itself keeps its own item.
			if r, _ := utf8.DecodeRune(f.out); r == src[j0].r {
				out = append(out, src[j0])
				pos = end
				continue
			}
		}
		for b := f.out; len(b) > 0; {
			r, size := utf8.DecodeRune(b)
			out = append(out, item{r: r, s: s, e: e})
			b = b[size:]
		}
		pos = end
	}
	f.next = out
	f.swap()
}

// decompose replaces every rune outside alphabet with its canonical
// decomposition minus nonspacing marks. It reports whether anything was
// decomposed, in which case the caller recomposes with NFC.
func (f *folder) decompose(alphabet func(rune) bool) bool {
	changed := false
	out := f.next[:0]
	var one [utf8.UTFMax]byte
	for _, it := range f.cur {
		if it.r < utf8.RuneSelf || (alphabet != nil && alphabet(it.r)) {
			out = append(out, it)
			continue
		}
		n := utf8.EncodeRune(one[:], it.r)
		f.out = norm.NFD.Append(f.out[:0], one[:n]...)
		if len(f.out) == n && string(f.out) == string(one[:n]) && !unicode.Is(unicode.Mn, it.r) {
			out = append(out, it)
			continue
		}
		changed = true
		for b := f.out; len(b) > 0; {
			r, size := utf8.DecodeRune(b)
			b = b[size:]
			if unicode.Is(unicode.Mn, r) {
				continue
			}
			out = append(out, item{r: r, s: it.s, e: it.e})
		}
	}
	f.next = out
	f.swap()
	return changed
}

// applyMap replaces runes found in m with their (possibly empty or
// multi-rune) replacement.
func (f *folder) applyMap(m map[rune]string) {
	out := f.next[:0]
	for _, it := range f.cur {
		rep, ok := m[it.r]
		if !ok {
			out = append(out, it)
			continue
		}
		for _, r := range rep {
			out = append(out, item{r: r, s: it.s, e: it.e})
		}
	}
	f.next = out
	f.swap()
}

// applyDigraphs scans left to right and at each position replaces the
// longest matching From with To. The replacement covers the union of the
// original ranges of the replaced runes.
func (f *folder) applyDigraphs(ds []Digraph) {
	out := f.next[:0]
	src := f.cur
	for i := 0; i < len(src); {
		best, bestLen := -1, 0
		for d := range ds {
			if k := matchPrefix(src[i:], ds[d].From); k > bestLen {
				best, bestLen = d, k
			}
		}
		if best < 0 {
			out = append(out, src[i])
			i++
			continue
		}
		s, e := src[i].s, src[i].e
		for _, it := range src[i : i+bestLen] {
			s, e = min(s, it.s), max(e, it.e)
		}
		for _, r := range ds[best].To {
			out = append(out, item{r: r, s: s, e: e})
		}
		i += bestLen
	}
	f.next = out
	f.swap()
}

// matchPrefix returns the rune length of from if src starts with it, and 0
// otherwise (also for an empty from).
func matchPrefix(src []item, from string) int {
	k := 0
	for _, r := range from {
		if k >= len(src) || src[k].r != r {
			return 0
		}
		k++
	}
	return k
}

// isMaskRune reports whether r can mask a letter.
func isMaskRune(r rune) bool { return r == '*' || r == '?' }

// markWildcards marks every maximal run of '*' and '?' that has a word rune
// on both sides.
func markWildcards(items []item) {
	for i := 0; i < len(items); {
		if !isMaskRune(items[i].r) {
			i++
			continue
		}
		j := i
		for j < len(items) && isMaskRune(items[j].r) {
			j++
		}
		if i > 0 && j < len(items) && isWordRune(items[i-1].r) && isWordRune(items[j].r) {
			for k := i; k < j; k++ {
				items[k].wild = true
			}
		}
		i = j
	}
}

// collapse merges runs of equal runes; masked letters are never merged.
func (f *folder) collapse() {
	out := f.next[:0]
	for _, it := range f.cur {
		if n := len(out); n > 0 && !it.wild && !out[n-1].wild && out[n-1].r == it.r {
			last := &out[n-1]
			last.s, last.e = min(last.s, it.s), max(last.e, it.e)
			last.merged += it.merged + 1
			continue
		}
		out = append(out, it)
	}
	f.next = out
	f.swap()
}

// fill removes separators and stores the result in t. With collapse set,
// equal runes separated only by separators are merged into one run as well;
// masked letters never merge.
func (t *Text) fill(items []item, isSep func(rune) bool, collapse bool) {
	n := 0
	for _, it := range items {
		if it.wild || !isSep(it.r) {
			n++
		}
	}
	t.Runes = make([]rune, 0, n)
	t.Start = make([]int, 0, n)
	t.End = make([]int, 0, n)
	t.Run = make([]int, 0, n)
	t.PieceOff = make([]int, 0, n)
	t.PieceNum = make([]int, 0, n)
	t.PieceStart = make([]int, 0, n)
	t.PieceEnd = make([]int, 0, n)
	t.PieceRun = make([]int, 0, n)
	t.SepBefore = make([]bool, 0, n)
	t.Wild = make([]bool, 0, n)
	sep := false
	for _, it := range items {
		if !it.wild && isSep(it.r) {
			sep = true
			continue
		}
		if last := len(t.Runes) - 1; collapse && sep && last >= 0 &&
			!it.wild && !t.Wild[last] && t.Runes[last] == it.r {
			t.Start[last] = min(t.Start[last], it.s)
			t.End[last] = max(t.End[last], it.e)
			t.Run[last] += it.merged + 1
			// The pieces of the last run are the last pieces appended.
			t.PieceNum[last]++
			t.addPiece(it)
			sep = false
			continue
		}
		t.SepBefore = append(t.SepBefore, sep && len(t.Runes) > 0)
		t.Runes = append(t.Runes, it.r)
		t.Start = append(t.Start, it.s)
		t.End = append(t.End, it.e)
		t.Run = append(t.Run, it.merged+1)
		t.PieceOff = append(t.PieceOff, len(t.PieceRun))
		t.PieceNum = append(t.PieceNum, 1)
		t.addPiece(it)
		t.Wild = append(t.Wild, it.wild)
		sep = false
	}
}

// addPiece appends it as a new piece.
func (t *Text) addPiece(it item) {
	t.PieceStart = append(t.PieceStart, it.s)
	t.PieceEnd = append(t.PieceEnd, it.e)
	t.PieceRun = append(t.PieceRun, it.merged+1)
}
