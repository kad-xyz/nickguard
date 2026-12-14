package normalize

import (
	"reflect"
	"strings"
	"sync"
	"testing"
	"unicode"
)

var testRu = &Language{
	Code:     "ru",
	Alphabet: func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) },
	Fold:     map[rune]rune{'ё': 'е'},
}

var testCyr = &View{
	Name: "cyr",
	Map:  map[rune]string{'x': "х", 'y': "у", '1': "и", '3': "з"},
}

var testLat = &View{
	Name:     "lat",
	Map:      map[rune]string{'х': "h", 'у': "u", 'й': "i", 'ш': "sh"},
	Digraphs: []Digraph{{From: "kh", To: "h"}},
}

// checkInvariants verifies the structural guarantees every Text must hold.
func checkInvariants(t *testing.T, in string, got Text) {
	t.Helper()
	n := len(got.Runes)
	if len(got.Start) != n || len(got.End) != n || len(got.Run) != n ||
		len(got.SepBefore) != n || len(got.Wild) != n || len(got.PieceOff) != n || len(got.PieceNum) != n {
		t.Fatalf("%q: slice lengths differ: runes=%d start=%d end=%d run=%d sep=%d wild=%d off=%d num=%d",
			in, n, len(got.Start), len(got.End), len(got.Run), len(got.SepBefore), len(got.Wild),
			len(got.PieceOff), len(got.PieceNum))
	}
	p := len(got.PieceRun)
	if len(got.PieceStart) != p || len(got.PieceEnd) != p {
		t.Fatalf("%q: piece slice lengths differ: run=%d start=%d end=%d", in, p, len(got.PieceStart), len(got.PieceEnd))
	}
	next := 0 // pieces are stored run by run, in order
	for i := 0; i < n; i++ {
		if got.Start[i] < 0 || got.Start[i] >= got.End[i] || got.End[i] > len(got.Orig) {
			t.Errorf("%q: bad range at %d: [%d,%d) orig len %d", in, i, got.Start[i], got.End[i], len(got.Orig))
		}
		if i > 0 && got.Start[i] < got.Start[i-1] {
			t.Errorf("%q: Start not monotonic at %d: %v", in, i, got.Start)
		}
		if got.Run[i] < 1 {
			t.Errorf("%q: Run[%d] = %d", in, i, got.Run[i])
		}
		if got.PieceOff[i] != next || got.PieceNum[i] < 1 || next+got.PieceNum[i] > p {
			t.Fatalf("%q: bad pieces of run %d: off %d num %d, want off %d of %d",
				in, i, got.PieceOff[i], got.PieceNum[i], next, p)
		}
		sum := 0
		for k := next; k < next+got.PieceNum[i]; k++ {
			sum += got.PieceRun[k]
			if got.PieceRun[k] < 1 || got.PieceStart[k] < got.Start[i] || got.PieceEnd[k] > got.End[i] ||
				got.PieceStart[k] >= got.PieceEnd[k] || (k > next && got.PieceStart[k] < got.PieceEnd[k-1]) {
				t.Errorf("%q: bad piece %d of run %d: [%d,%d) run %d within [%d,%d)",
					in, k, i, got.PieceStart[k], got.PieceEnd[k], got.PieceRun[k], got.Start[i], got.End[i])
			}
		}
		if sum != got.Run[i] {
			t.Errorf("%q: piece runs of run %d sum to %d, want %d", in, i, sum, got.Run[i])
		}
		next += got.PieceNum[i]
	}
	if next != p {
		t.Errorf("%q: %d pieces belong to no run", in, p-next)
	}
	if n > 0 && got.SepBefore[0] {
		t.Errorf("%q: SepBefore[0] must be false", in)
	}
}

func fold(t *testing.T, s string, lang *Language, view *View, o Options) Text {
	t.Helper()
	got := Fold(s, lang, view, o)
	checkInvariants(t, s, got)
	return got
}

func TestFoldKeepsAlphabetLetters(t *testing.T) {
	got := fold(t, "ХУЙ", testRu, testCyr, DefaultOptions())
	if string(got.Runes) != "хуй" {
		t.Fatalf("Runes = %q, want %q", string(got.Runes), "хуй")
	}
}

func TestFoldDiacriticsWithoutAlphabet(t *testing.T) {
	// Without a language pack nothing is protected: й decomposes to и.
	got := fold(t, "ХУЙ", nil, nil, DefaultOptions())
	if string(got.Runes) != "хуи" {
		t.Fatalf("Runes = %q, want %q", string(got.Runes), "хуи")
	}
}

func TestFoldLanguageFold(t *testing.T) {
	got := fold(t, "ёлка", testRu, testCyr, DefaultOptions())
	if string(got.Runes) != "елка" {
		t.Fatalf("Runes = %q, want %q", string(got.Runes), "елка")
	}
}

func TestFoldViewMapPositions(t *testing.T) {
	got := fold(t, "xyй", testRu, testCyr, DefaultOptions())
	if string(got.Runes) != "хуй" {
		t.Fatalf("Runes = %q, want %q", string(got.Runes), "хуй")
	}
	if !reflect.DeepEqual(got.Start, []int{0, 1, 2}) || !reflect.DeepEqual(got.End, []int{1, 2, 3}) {
		t.Fatalf("Start = %v End = %v", got.Start, got.End)
	}
	if got.Orig[0] != 'x' {
		t.Fatalf("Orig must keep the raw input, got %q", string(got.Orig))
	}
}

func TestFoldCollapseRepeats(t *testing.T) {
	got := fold(t, "хууууй", testRu, testCyr, DefaultOptions())
	if string(got.Runes) != "хуй" {
		t.Fatalf("Runes = %q, want %q", string(got.Runes), "хуй")
	}
	if !reflect.DeepEqual(got.Run, []int{1, 4, 1}) {
		t.Fatalf("Run = %v", got.Run)
	}
	if got.Start[1] != 1 || got.End[1] != 5 {
		t.Fatalf("range of collapsed run = [%d,%d), want [1,5)", got.Start[1], got.End[1])
	}
}

func TestFoldSeparators(t *testing.T) {
	got := fold(t, "х_у_й", testRu, testCyr, DefaultOptions())
	if string(got.Runes) != "хуй" {
		t.Fatalf("Runes = %q, want %q", string(got.Runes), "хуй")
	}
	if !reflect.DeepEqual(got.SepBefore, []bool{false, true, true}) {
		t.Fatalf("SepBefore = %v", got.SepBefore)
	}
	if !reflect.DeepEqual(got.Start, []int{0, 2, 4}) {
		t.Fatalf("Start = %v", got.Start)
	}
}

// pieces returns the (start, end, run) triples of the pieces of run i.
func pieces(t Text, i int) [][3]int {
	var out [][3]int
	for k := t.PieceOff[i]; k < t.PieceOff[i]+t.PieceNum[i]; k++ {
		out = append(out, [3]int{t.PieceStart[k], t.PieceEnd[k], t.PieceRun[k]})
	}
	return out
}

func TestFoldCollapseAcrossSeparators(t *testing.T) {
	got := fold(t, "х_х", testRu, testCyr, DefaultOptions())
	if string(got.Runes) != "х" || !reflect.DeepEqual(got.Run, []int{2}) {
		t.Fatalf("Runes = %q Run = %v", string(got.Runes), got.Run)
	}
	if got.Start[0] != 0 || got.End[0] != 3 {
		t.Fatalf("range = [%d,%d), want [0,3)", got.Start[0], got.End[0])
	}
	if p := pieces(got, 0); !reflect.DeepEqual(p, [][3]int{{0, 1, 1}, {2, 3, 1}}) {
		t.Fatalf("х_х: pieces = %v", p)
	}

	ass := fold(t, "a_s_s", nil, nil, DefaultOptions())
	if string(ass.Runes) != "as" || !reflect.DeepEqual(ass.Run, []int{1, 2}) ||
		!reflect.DeepEqual(ass.PieceNum, []int{1, 2}) || !reflect.DeepEqual(ass.SepBefore, []bool{false, true}) {
		t.Fatalf("a_s_s: Runes = %q Run = %v PieceNum = %v SepBefore = %v",
			string(ass.Runes), ass.Run, ass.PieceNum, ass.SepBefore)
	}

	mixed := fold(t, "ss_s__sss", nil, nil, DefaultOptions())
	if string(mixed.Runes) != "s" || !reflect.DeepEqual(mixed.Run, []int{6}) {
		t.Fatalf("ss_s__sss: Runes = %q Run = %v", string(mixed.Runes), mixed.Run)
	}
	if p := pieces(mixed, 0); !reflect.DeepEqual(p, [][3]int{{0, 2, 2}, {3, 4, 1}, {6, 9, 3}}) {
		t.Fatalf("ss_s__sss: pieces = %v", p)
	}

	// Different runes keep their own pieces.
	two := fold(t, "aa_b", nil, nil, DefaultOptions())
	if !reflect.DeepEqual(two.PieceOff, []int{0, 1}) || !reflect.DeepEqual(two.PieceNum, []int{1, 1}) ||
		!reflect.DeepEqual(two.PieceRun, []int{2, 1}) {
		t.Fatalf("aa_b: off %v num %v run %v", two.PieceOff, two.PieceNum, two.PieceRun)
	}

	// Without collapsing nothing merges.
	o := DefaultOptions()
	o.CollapseRepeats = false
	off := fold(t, "х_х", testRu, testCyr, o)
	if string(off.Runes) != "хх" || !reflect.DeepEqual(off.Run, []int{1, 1}) || !reflect.DeepEqual(off.PieceNum, []int{1, 1}) {
		t.Fatalf("collapse off: Runes = %q Run = %v PieceNum = %v", string(off.Runes), off.Run, off.PieceNum)
	}
}

func TestFoldPatternAndNickAgree(t *testing.T) {
	a := fold(t, "khui", testRu, testLat, DefaultOptions())
	b := fold(t, "хуй", testRu, testLat, DefaultOptions())
	if string(a.Runes) != "hui" || string(b.Runes) != "hui" {
		t.Fatalf("got %q and %q, want both %q", string(a.Runes), string(b.Runes), "hui")
	}
	// The digraph "kh" covers both original runes.
	if !reflect.DeepEqual(a.Start, []int{0, 2, 3}) || !reflect.DeepEqual(a.End, []int{2, 3, 4}) {
		t.Fatalf("digraph positions: Start = %v End = %v", a.Start, a.End)
	}
}

func TestFoldMultiRuneMap(t *testing.T) {
	got := fold(t, "шу", testRu, testLat, DefaultOptions())
	if string(got.Runes) != "shu" {
		t.Fatalf("Runes = %q, want %q", string(got.Runes), "shu")
	}
	if !reflect.DeepEqual(got.Start, []int{0, 0, 1}) || !reflect.DeepEqual(got.End, []int{1, 1, 2}) {
		t.Fatalf("Start = %v End = %v", got.Start, got.End)
	}
}

func TestFoldMapToEmptyRemovesRune(t *testing.T) {
	v := &View{Name: "drop", Map: map[rune]string{'b': ""}}
	got := fold(t, "abc", nil, v, DefaultOptions())
	if string(got.Runes) != "ac" || !reflect.DeepEqual(got.Start, []int{0, 2}) {
		t.Fatalf("Runes = %q Start = %v", string(got.Runes), got.Start)
	}
	if !reflect.DeepEqual(got.SepBefore, []bool{false, false}) {
		t.Fatalf("SepBefore = %v", got.SepBefore)
	}
}

func TestFoldMappedSymbolIsLetter(t *testing.T) {
	v := &View{Name: "v", Map: map[rune]string{'@': "а"}}
	got := fold(t, "м@ма", nil, v, DefaultOptions())
	if string(got.Runes) != "мама" {
		t.Fatalf("Runes = %q, want %q", string(got.Runes), "мама")
	}
}

func TestFoldDigraphLongestFirst(t *testing.T) {
	v := &View{Name: "v", Digraphs: []Digraph{{From: "sh", To: "s"}, {From: "sch", To: "x"}, {From: "", To: "z"}}}
	got := fold(t, "schsh", nil, v, DefaultOptions())
	if string(got.Runes) != "xs" {
		t.Fatalf("Runes = %q, want %q", string(got.Runes), "xs")
	}
	if !reflect.DeepEqual(got.Start, []int{0, 3}) || !reflect.DeepEqual(got.End, []int{3, 5}) {
		t.Fatalf("Start = %v End = %v", got.Start, got.End)
	}
}

func TestFoldWildcards(t *testing.T) {
	got := fold(t, "f**k", nil, nil, DefaultOptions())
	if string(got.Runes) != "f**k" {
		t.Fatalf("Runes = %q, want %q", string(got.Runes), "f**k")
	}
	if !reflect.DeepEqual(got.Wild, []bool{false, true, true, false}) {
		t.Fatalf("Wild = %v", got.Wild)
	}
	if !reflect.DeepEqual(got.Run, []int{1, 1, 1, 1}) {
		t.Fatalf("Run = %v", got.Run)
	}

	for _, s := range []string{"*fk", "fk*", "f*_k", "f **k"} {
		g := fold(t, s, nil, nil, DefaultOptions())
		if string(g.Runes) != "fk" {
			t.Errorf("%q: Runes = %q, want %q", s, string(g.Runes), "fk")
		}
	}

	mixed := fold(t, "п?*зда", testRu, testCyr, DefaultOptions())
	if string(mixed.Runes) != "п?*зда" || !mixed.Wild[1] || !mixed.Wild[2] {
		t.Fatalf("Runes = %q Wild = %v", string(mixed.Runes), mixed.Wild)
	}

	o := DefaultOptions()
	o.Wildcards = false
	off := fold(t, "a*b_c", nil, nil, o)
	if string(off.Runes) != "abc" {
		t.Fatalf("Wildcards off: Runes = %q, want %q", string(off.Runes), "abc")
	}
	if !reflect.DeepEqual(off.Wild, []bool{false, false, false}) {
		t.Fatalf("Wildcards off: Wild = %v", off.Wild)
	}
}

func TestFoldUnicodeSteps(t *testing.T) {
	cases := []struct{ in, want string }{
		{"\uff46\uff55\uff43\uff4b", "fuck"},
		{"fu\u200bck", "fuck"},
		{"café", "cafe"},
		{"cafe\u0301", "cafe"},
	}
	for _, c := range cases {
		got := fold(t, c.in, nil, nil, DefaultOptions())
		if string(got.Runes) != c.want {
			t.Errorf("%q: Runes = %q, want %q", c.in, string(got.Runes), c.want)
		}
		for _, sb := range got.SepBefore {
			if sb {
				t.Errorf("%q: unexpected separator: %v", c.in, got.SepBefore)
			}
		}
	}

	dec := fold(t, "cafe\u0301", nil, nil, DefaultOptions())
	if dec.Start[3] != 3 || dec.End[3] != 5 {
		t.Fatalf("decomposed é covers [%d,%d), want [3,5)", dec.Start[3], dec.End[3])
	}

	lig := fold(t, "\ufb01x", nil, nil, DefaultOptions()) // ligature "fi"
	if string(lig.Runes) != "fix" ||
		!reflect.DeepEqual(lig.Start, []int{0, 0, 1}) || !reflect.DeepEqual(lig.End, []int{1, 1, 2}) {
		t.Fatalf("ligature: Runes = %q Start = %v End = %v", string(lig.Runes), lig.Start, lig.End)
	}
}

func TestFoldCombiningMarksAreSeparators(t *testing.T) {
	for _, in := range []string{"fu\u20ddck", "fu\u0903ck", "f\u0488uck"} {
		got := fold(t, in, nil, nil, DefaultOptions())
		if string(got.Runes) != "fuck" {
			t.Errorf("%q: Runes = %q, want %q", in, string(got.Runes), "fuck")
		}
	}
	// U+0488 belongs to the Cyrillic script, so the alphabet keeps it
	// through diacritics removal; it must still be removed as a separator.
	got := fold(t, "ху\u0488й", testRu, testCyr, DefaultOptions())
	if string(got.Runes) != "хуй" {
		t.Fatalf("Runes = %q, want %q", string(got.Runes), "хуй")
	}
	// Spacing marks are not mask neighbours.
	mask := fold(t, "f\u0903*\u0903k", nil, nil, DefaultOptions())
	if string(mask.Runes) != "fk" {
		t.Fatalf("Runes = %q, want %q", string(mask.Runes), "fk")
	}
}

func TestFoldDecomposedShortIWithoutNFKC(t *testing.T) {
	o := DefaultOptions()
	o.NFKC = false
	// Without NFKC the breve stays a separate nonspacing mark and is
	// stripped, so a decomposed "й" folds to "и"; the range covers both runes.
	got := fold(t, "\u0438\u0306", testRu, testCyr, o)
	if string(got.Runes) != "и" || got.Start[0] != 0 || got.End[0] != 1 {
		t.Fatalf("Runes = %q Start = %v End = %v", string(got.Runes), got.Start, got.End)
	}
	// With NFKC it is composed first and kept by the alphabet.
	if got := fold(t, "\u0438\u0306", testRu, testCyr, DefaultOptions()); string(got.Runes) != "й" {
		t.Fatalf("with NFKC: Runes = %q, want %q", string(got.Runes), "й")
	}
}

func TestFoldInvalidUTF8(t *testing.T) {
	got := fold(t, "a\xffb", nil, nil, DefaultOptions())
	if !got.Invalid {
		t.Fatal("Invalid = false, want true")
	}
	if len(got.Orig) != 3 || got.Orig[1] != unicode.ReplacementChar {
		t.Fatalf("Orig = %q", string(got.Orig))
	}
	if string(got.Runes) != "ab" || !reflect.DeepEqual(got.SepBefore, []bool{false, true}) {
		t.Fatalf("Runes = %q SepBefore = %v", string(got.Runes), got.SepBefore)
	}
	if fold(t, "ab", nil, nil, DefaultOptions()).Invalid {
		t.Fatal("valid input reported Invalid")
	}
}

func TestFoldNoPanic(t *testing.T) {
	inputs := []string{
		"",
		"👨\u200d👩\u200d👧",
		"مرحبا",
		"日本語",
		"é\u0301\u0301",
		"e\u0301\u0301\u0301",
		"\xed\xa0\x80",
		"\xff\xfe\xfd",
		"___",
		"**",
		"a" + string(make([]byte, 3)) + "b",
		"한국어",
		"क\u093eर", // Devanagari with a spacing mark
		"x" + strings.Repeat("\u0301", 100) + "y",
		"ΩÅẛ\u0323",
	}
	views := []*View{nil, testCyr, testLat}
	langs := []*Language{nil, testRu}
	for _, in := range inputs {
		for _, l := range langs {
			for _, v := range views {
				fold(t, in, l, v, DefaultOptions())
				fold(t, in, l, v, Options{})
			}
		}
	}
}

func TestFoldHostileTables(t *testing.T) {
	lang := &Language{Code: "x", Fold: map[rune]rune{'a': -1, 'b': 0x110000, 'c': 0xD800}}
	view := &View{
		Name:     "x",
		Map:      map[rune]string{'d': "\xff\xfe", 'e': ""},
		Digraphs: []Digraph{{From: "\xff", To: ""}, {From: "", To: "q"}, {From: "fg", To: "\xed\xa0\x80"}},
	}
	fold(t, "abcdefg", lang, view, DefaultOptions())
}

func TestFoldConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				got := Fold("\uff4b\uff48ууууй café x_y", testRu, testLat, DefaultOptions())
				if string(got.Runes) != "huicafexy" {
					t.Errorf("Runes = %q", string(got.Runes))
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestOptionsToggles(t *testing.T) {
	type tc struct {
		name    string
		in      string
		lang    *Language
		view    *View
		disable func(*Options)
		on, off string
	}
	cases := []tc{
		{"NFKC", "\uff46\uff55\uff43\uff4b", nil, nil, func(o *Options) { o.NFKC = false }, "fuck", "\uff46\uff55\uff43\uff4b"},
		{"Lower", "ABC", nil, nil, func(o *Options) { o.Lower = false }, "abc", "ABC"},
		{"StripDiacritics", "café", nil, nil, func(o *Options) { o.StripDiacritics = false }, "cafe", "café"},
		{"CollapseRepeats", "хууууй", testRu, testCyr, func(o *Options) { o.CollapseRepeats = false }, "хуй", "хууууй"},
		{"Wildcards", "f**k", nil, nil, func(o *Options) { o.Wildcards = false }, "f**k", "fk"},
		{"IsSeparator", "a_b", nil, nil, func(o *Options) { o.IsSeparator = func(rune) bool { return false } }, "ab", "a_b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := fold(t, c.in, c.lang, c.view, DefaultOptions()); string(got.Runes) != c.on {
				t.Fatalf("enabled: Runes = %q, want %q", string(got.Runes), c.on)
			}
			o := DefaultOptions()
			c.disable(&o)
			if got := fold(t, c.in, c.lang, c.view, o); string(got.Runes) != c.off {
				t.Fatalf("disabled: Runes = %q, want %q", string(got.Runes), c.off)
			}
		})
	}

	t.Run("StripInvisible", func(t *testing.T) {
		in := "fu\u200bck"
		on := fold(t, in, nil, nil, DefaultOptions())
		o := DefaultOptions()
		o.StripInvisible = false
		off := fold(t, in, nil, nil, o)
		if string(on.Runes) != "fuck" || on.SepBefore[2] {
			t.Fatalf("enabled: Runes = %q SepBefore = %v", string(on.Runes), on.SepBefore)
		}
		// The zero-width space survives and is then treated as a separator.
		if string(off.Runes) != "fuck" || !off.SepBefore[2] {
			t.Fatalf("disabled: Runes = %q SepBefore = %v", string(off.Runes), off.SepBefore)
		}
	})

	t.Run("Defaults", func(t *testing.T) {
		o := DefaultOptions()
		if !o.NFKC || !o.StripInvisible || !o.Lower || !o.StripDiacritics || !o.CollapseRepeats || !o.Wildcards || o.IsSeparator != nil {
			t.Fatalf("DefaultOptions = %+v", o)
		}
	})
}

func TestTables(t *testing.T) {
	for _, r := range []rune{' ', '_', '.', '-', '*', '$', '\t', unicode.ReplacementChar, '\u0301', '\u0903', '\u20dd', '\u0488'} {
		if !DefaultSeparator(r) {
			t.Errorf("DefaultSeparator(%U) = false", r)
		}
	}
	for _, r := range []rune{'a', 'Я', '7', '日'} {
		if DefaultSeparator(r) {
			t.Errorf("DefaultSeparator(%U) = true", r)
		}
	}
	for _, r := range []rune{'\u200b', '\u200c', '\u200d', '\u200e', '\u202e', '\u2066', '\ufeff', '\u00ad', '\u034f', '\u0000', '\u007f', '\ufe0f', '\u3164'} {
		if !IsInvisible(r) {
			t.Errorf("IsInvisible(%U) = false", r)
		}
	}
	for _, r := range []rune{'a', ' ', '\t', '\n', '_', '\u0301'} {
		if IsInvisible(r) {
			t.Errorf("IsInvisible(%U) = true", r)
		}
	}
}

func FuzzFold(f *testing.F) {
	for _, s := range []string{"хууууй", "f**k", "a\xffb", "\uff46\uff55\uff43\uff4b", "e\u0301\u0301", "\ufb01", "khui", "👨\u200d👩\u200d👧"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, v := range []*View{nil, testCyr, testLat} {
			checkInvariants(t, s, Fold(s, testRu, v, DefaultOptions()))
		}
	})
}
