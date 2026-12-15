package nickguard_test

import (
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// testLang mirrors the stub language of the normalize tests, plus a hard
// sign that folds to nothing.
var testLang = &normalize.Language{
	Code:     "t",
	Alphabet: func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) },
	Fold:     map[rune]rune{'ё': 'е'},
	Views: []normalize.View{
		{Name: "cyr", Map: map[rune]string{'x': "х", 'y': "у", '1': "и", '3': "з", 'ъ': ""}},
		{
			Name:     "lat",
			Map:      map[rune]string{'х': "h", 'у': "u", 'й': "i", 'ш': "sh", 'ъ': ""},
			Digraphs: []normalize.Digraph{{From: "kh", To: "h"}},
		},
	},
}

func r(pattern string, m rule.MatchMode, a rule.Action, category, locale string) rule.Rule {
	return rule.Rule{Pattern: pattern, Match: m, Action: a, Category: category, Locale: locale}
}

func testRules() []rule.Rule {
	return []rule.Rule{
		r("хуй", rule.Contains, rule.Block, "profanity", "t"),
		r("мудак", rule.Token, rule.Block, "abuse", "t"),
		r("бля", rule.Contains, rule.Block, "profanity", "t"),
		r("оскорблять", rule.Token, rule.Allow, "", "t"),
		r("анал", rule.Token, rule.Block, "sexual", "t"),
		r("казино", rule.Token, rule.Review, "advertising", "t"),
		r("админ", rule.Exact, rule.Reserved, "impersonation", "t"),
		r("ass", rule.Token, rule.Block, "profanity", ""),
		r("fuck", rule.Prefix, rule.Block, "profanity", ""),
	}
}

func testPack() nickguard.Pack {
	cat := func(name string) nickguard.Category { return nickguard.Category{Name: name} }
	return nickguard.Pack{
		Name:     "t",
		Language: testLang,
		Rules:    testRules(),
		Categories: []nickguard.Category{
			cat("profanity"), cat("abuse"), cat("sexual"), cat("advertising"), cat("impersonation"),
		},
	}
}

func newGuard(t *testing.T, opts ...nickguard.Option) *nickguard.Guard {
	t.Helper()
	g, err := nickguard.New(append([]nickguard.Option{nickguard.WithPacks(testPack())}, opts...)...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return g
}

func expectAction(t *testing.T, g *nickguard.Guard, nick string, want rule.Action) nickguard.Decision {
	t.Helper()
	d := g.Check(nick)
	if d.Action != want {
		t.Errorf("Check(%q).Action = %s, want %s; findings %+v", nick, d.Action, want, d.Findings)
	}
	return d
}

func TestCheckTable(t *testing.T) {
	g := newGuard(t)
	tests := []struct {
		nicks    []string
		want     rule.Action
		category string
	}{
		{[]string{"хуй", "ХУЙ", "superхуй2000", "xyй", "хууууй", "х_у_й", "х у й"}, rule.Block, "profanity"},
		{[]string{"мудак", "мудак1", "1мудак", "Крутой_мудак", "BigМудак"}, rule.Block, "abuse"},
		{[]string{"мудаки", "немудак"}, rule.None, ""},
		{[]string{"м_у_д_а_к"}, rule.Block, "abuse"},
		{[]string{"му_дак"}, rule.None, ""},
		{[]string{"канал", "анальгин"}, rule.None, ""},
		{[]string{"анал", "Анал_2000"}, rule.Block, "sexual"},
		{[]string{"оскорблять"}, rule.None, ""},
		{[]string{"казино"}, rule.Review, "advertising"},
		{[]string{"админ", "Админ", "а_д_м_и_н"}, rule.Reserved, "impersonation"},
		{[]string{"суперадмин"}, rule.None, ""},
		{[]string{"ass", "big_ass", "ass2000", "asssss"}, rule.Block, "profanity"},
		{[]string{"as", "class", "assassin", "pass"}, rule.None, ""},
		{[]string{"fucker", "fuck", "Mr_fucking"}, rule.Block, "profanity"},
		{[]string{"motherfuck"}, rule.None, ""},
	}
	for _, tt := range tests {
		for _, nick := range tt.nicks {
			d := expectAction(t, g, nick, tt.want)
			if tt.want == rule.None {
				if len(d.Findings) != 0 {
					t.Errorf("Check(%q): want no findings, got %+v", nick, d.Findings)
				}
				continue
			}
			if len(d.Findings) == 0 || d.Findings[0].Category != tt.category || d.Findings[0].Code != "rule.match" {
				t.Errorf("Check(%q): want first finding rule.match/%s, got %+v", nick, tt.category, d.Findings)
			}
		}
	}
}

func guardWith(t *testing.T, rules ...rule.Rule) *nickguard.Guard {
	t.Helper()
	p := testPack()
	p.Rules = rules
	g, err := nickguard.New(nickguard.WithPacks(p))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return g
}

// A lower-case letter followed by an upper-case one is a word boundary on
// either edge of a match; upper followed by lower is not.
func TestCheckCaseBoundary(t *testing.T) {
	g := guardWith(t,
		r("fuck", rule.Token, rule.Block, "profanity", ""),
		r("хуй", rule.Token, rule.Block, "profanity", "t"),
		r("shit", rule.Token, rule.Block, "profanity", ""),
		r("cunt", rule.Token, rule.Block, "profanity", ""),
		r("ass", rule.Suffix, rule.Block, "profanity", ""),
		r("dick", rule.Prefix, rule.Block, "profanity", ""),
	)
	for nick, span := range map[string]nickguard.Span{
		"fu*kYou":       {Start: 0, End: 4}, // masked-letter pass
		"BigFu*kYou":    {Start: 3, End: 7},
		"dickHead":      {Start: 0, End: 4}, // PREFIX ignores the right edge
		"BigDickEnergy": {Start: 3, End: 7},
		"bigDICKenergy": {Start: 3, End: 7},
		"fuckYou":       {Start: 0, End: 4},
		"FuckYou":       {Start: 0, End: 4},
		"хуйМоржовый":   {Start: 0, End: 3},
		"ShitHappens":   {Start: 0, End: 4},
		"assKing":       {Start: 0, End: 3},
		"BigFuck":       {Start: 3, End: 7},
		"bigFuckYou":    {Start: 3, End: 7},
		"fuck1":         {Start: 0, End: 4},
		"fuckх":         {Start: 0, End: 4},
	} {
		d := expectAction(t, g, nick, rule.Block)
		if len(d.Findings) != 1 || d.Findings[0].Span != span {
			t.Errorf("Check(%q): want one finding with span %v, got %+v", nick, span, d.Findings)
		}
	}
	for _, nick := range []string{
		"Scunthorpe", "FUCKing", "fucking", "Fucking", "SHITty", "mefuck", "хуйня",
		"fu*king", "FU*King", "bigdick", "BIGDick",
	} {
		expectAction(t, g, nick, rule.None)
	}
}

// digitLang reads some digits and symbols as Latin letters; 2, 7 and 9
// stay digits.
var digitLang = &normalize.Language{
	Code: "d",
	Views: []normalize.View{{
		Name: "lat",
		Map: map[rune]string{
			'1': "i", '3': "e", '4': "a", '5': "s", '0': "o", '8': "b",
			'@': "a", '$': "s", '!': "i", '+': "t",
		},
	}},
}

func digitGuard(t *testing.T) *nickguard.Guard {
	t.Helper()
	tok := func(p string) rule.Rule { return r(p, rule.Token, rule.Block, "profanity", "d") }
	g, err := nickguard.New(nickguard.WithPacks(nickguard.Pack{
		Name:     "d",
		Language: digitLang,
		Rules: []rule.Rule{
			tok("ass"), tok("hui"), tok("anal"), tok("manda"), tok("fuck"), tok("shit"),
			tok("bitch"), tok("cock"), tok("fucking"), tok("suka"), tok("pizda"),
			tok("dick"), tok("cum"), tok("kill"), tok("nigga"),
			r("suck", rule.Prefix, rule.Block, "profanity", "d"),
			r("hole", rule.Suffix, rule.Block, "profanity", "d"),
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// A digit that the view reads as a letter continues the word past the edge
// of a match only through a run of such digits that reaches a real letter
// in the same piece. Symbol lookalikes, digits the view does not fold and
// the word digits 2, 4 and 8 end the word. Inside a match a lookalike is a
// letter. Case and script are compared between the nearest real letters.
func TestCheckDigitLookalikeBoundary(t *testing.T) {
	g := digitGuard(t)
	for _, nick := range []string{
		"hu1k", "m4nda1or", "c4nal", "a55et", "c1ass", "a1ass", "a$$et", "cl@ss", "c1@ss",
		// The 5 only repeats the real s: it is trimmed from the match and,
		// outside, a digit lookalike that reaches a letter.
		"ass5et", "class55",
		// A match made only of digits is a number, not a word: alone,
		// next to separators or next to other digits.
		"2455", "1455", "Max19455", "Sasha2455", "User1455",
		"455", "_455_", "Tom_455", "4_5_5", "0055",
		"Big4ss", "BIG4ss", "Bigass", "BIGass",
		"a5ucker", "hol3s", "hole1s",
		// Accepted losses, the price of reading "c1ass" as one word.
		"fUck1you", "ass1a", "my4ss", "d1ck5ucker",
	} {
		expectAction(t, g, nick, rule.None)
	}
	for _, nick := range []string{
		// Symbol lookalikes, unfolded digits and word digits end the word.
		"fuck!you", "fuck+you", "fuck@you", "fuck12you", "c21ass", "fuck2you", "c2ass",
		"fuck4you", "ass4ever", "cum4me", "kill4fun", "fu*k4you", "fuck8all",
		// Runs of lookalike digits with no letter beyond read as a number.
		"11ass", "ass1_a", "as5_hole", "a55_hole", "sh1t5", "55ass",
		// A trailing lookalike that only repeats the last real letter is
		// trimmed from the match; outside, the word digit 4 ends the word.
		"suka4ever", "suka4you", "sukA4ever", "nigga4life",
		// A symbol or a letter in the match makes it a word.
		"@$$", "a$$", "4$$", "a_5_5", "Tom_a55",
		// "a55" has a real letter; the unfolded 2 is a boundary.
		"a552",
		// Case through a lookalike.
		"Big4SS", "BigASS",
		// PREFIX "suck" and SUFFIX "hole" with lookalikes at either edge.
		"5ucker", "1sucker", "5uck3r", "a55hol3", "hole1", "5hole", "suck1",
	} {
		expectAction(t, g, nick, rule.Block)
	}
	for nick, span := range map[string]nickguard.Span{
		"ass1":      {Start: 0, End: 3},
		"ass123":    {Start: 0, End: 3},
		"1ass":      {Start: 1, End: 4},
		"0055ass":   {Start: 4, End: 7},
		"fuck007":   {Start: 0, End: 4},
		"shit_4":    {Start: 0, End: 4},
		"fuck2":     {Start: 0, End: 4},
		"2fuck":     {Start: 1, End: 5},
		"fuck2k":    {Start: 0, End: 4}, // 2 is not folded: a digit, a boundary
		"sh1t":      {Start: 0, End: 4},
		"5hit":      {Start: 0, End: 4},
		"a55":       {Start: 0, End: 3},
		"ass5":      {Start: 0, End: 3}, // the trimmed 5 is not in the span
		"suka4ever": {Start: 0, End: 4},
		"b1tch":     {Start: 0, End: 5},
		"fuck1ng":   {Start: 0, End: 7},
		"5uka":      {Start: 0, End: 4},
		"p1zda":     {Start: 0, End: 5},
		"B1gC0ck":   {Start: 3, End: 7},
		"$h1t":      {Start: 0, End: 4},
		"my_a55":    {Start: 3, End: 6},
		"a55_1":     {Start: 0, End: 3},
		"Sasha_a55": {Start: 6, End: 9},
		"Big4SS":    {Start: 3, End: 6},
	} {
		d := expectAction(t, g, nick, rule.Block)
		if len(d.Findings) != 1 || d.Findings[0].Span != span {
			t.Errorf("Check(%q): want one finding with span %v, got %+v", nick, span, d.Findings)
		}
	}

	// The Cyrillic stub view reads 1 as и; its lat view does not.
	ru := guardWith(t, r("пизда", rule.Token, rule.Block, "profanity", "t"),
		r("мудак", rule.Token, rule.Block, "abuse", "t"))
	expectAction(t, ru, "п1зда", rule.Block)
	expectAction(t, ru, "мудак1", rule.Block)
	expectAction(t, ru, "1мудак", rule.Block)
}

// A digit folded in one view and not in another: each view applies its
// own reading, and the strictest result wins.
func TestCheckDigitLookalikePerView(t *testing.T) {
	lang := &normalize.Language{
		Code: "v",
		Views: []normalize.View{
			{Name: "fold", Map: map[rune]string{'1': "i"}},
			{Name: "plain"},
		},
	}
	g, err := nickguard.New(nickguard.WithPacks(nickguard.Pack{
		Name:     "v",
		Language: lang,
		Rules: []rule.Rule{
			r("ass", rule.Token, rule.Block, "profanity", "v"),
			r("hui", rule.Token, rule.Block, "profanity", "v"),
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	// "fold" reads c1ass as one word; in "plain" 1 is a digit and a boundary.
	d := expectAction(t, g, "c1ass", rule.Block)
	if len(d.Findings) != 1 || d.Findings[0].View != "plain" {
		t.Errorf("c1ass: want one finding from the plain view, got %+v", d.Findings)
	}
	// Only "fold" sees hui, and there the word goes on.
	expectAction(t, g, "hu1k", rule.None)
	d = expectAction(t, g, "hu1", rule.Block)
	if len(d.Findings) != 1 || d.Findings[0].View != "fold" {
		t.Errorf("hu1: want one finding from the fold view, got %+v", d.Findings)
	}
}

// Through a lookalike, a change of script between the nearest real letters
// is a boundary.
func TestCheckDigitLookalikeScript(t *testing.T) {
	lang := &normalize.Language{
		Code:     "c",
		Alphabet: func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) },
		Views:    []normalize.View{{Name: "cyr", Map: map[rune]string{'1': "и"}}},
	}
	g, err := nickguard.New(nickguard.WithPacks(nickguard.Pack{
		Name:     "c",
		Language: lang,
		Rules:    []rule.Rule{r("мудак", rule.Token, rule.Block, "abuse", "c")},
	}))
	if err != nil {
		t.Fatal(err)
	}
	expectAction(t, g, "мудак1abc", rule.Block) // Cyrillic, then Latin
	expectAction(t, g, "abc1мудак", rule.Block)
	expectAction(t, g, "мудак1ще", rule.None)  // the Cyrillic word goes on
	expectAction(t, g, "мудак1Ще", rule.Block) // lower, then upper
}

// Long runs of lookalike digits are checked in linear time: every match in
// "455455..." looks past a long run of digit lookalikes on both sides. The
// limit is the one of the long masked-nickname tests (relaxed under -race).
func TestCheckLongLookalikeRuns(t *testing.T) {
	g := digitGuard(t)
	ones, err := nickguard.New(nickguard.WithPacks(nickguard.Pack{
		Name:     "d",
		Language: digitLang,
		Rules:    []rule.Rule{r("i", rule.Token, rule.Block, "profanity", "d")},
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		g    *nickguard.Guard
		nick string
		want rule.Action
	}{
		{g, strings.Repeat("455", 33333), rule.None},         // a number
		{g, strings.Repeat("as5", 33333), rule.None},         // lookalike inside every match
		{ones, strings.Repeat("1", 100000), rule.None},       // a number
		{ones, "i" + strings.Repeat("1", 99999), rule.Block}, // a word with a letter
	} {
		start := time.Now()
		d := c.g.Check(c.nick)
		if el := time.Since(start); el > maskedTimeLimit {
			t.Errorf("Check of %d runes of %q... took %v, want under %v", len(c.nick), c.nick[:3], el, maskedTimeLimit)
		}
		if d.Action != c.want {
			t.Errorf("Check of %q...: Action = %s, want %s", c.nick[:3], d.Action, c.want)
		}
	}
	expectAction(t, g, "455", rule.None)
}

// allowGuard builds the digit stub pack with a blocking rule for "ass" in
// the given mode and the allow rules "mass" and "class" (CONTAINS).
func allowGuard(t *testing.T, assMode rule.MatchMode) *nickguard.Guard {
	t.Helper()
	g, err := nickguard.New(nickguard.WithPacks(nickguard.Pack{
		Name:     "d",
		Language: digitLang,
		Rules: []rule.Rule{
			r("ass", assMode, rule.Block, "profanity", "d"),
			r("mass", rule.Contains, rule.Allow, "", "d"),
			r("class", rule.Contains, rule.Allow, "", "d"),
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// An allow-listed word is a word a reader sees whole: an ALLOW match must
// not cross a separator or an invisible character, and spelling it letter
// by letter does not make it either. Repeats, case and lookalikes still
// fold as usual (case changes are covered by TestCheckAllowCaseChange).
func TestCheckAllowStaysInOnePiece(t *testing.T) {
	tok := allowGuard(t, rule.Token)
	for nick, span := range map[string]nickguard.Span{
		"m_ass":   {Start: 2, End: 5},
		"Tom_ass": {Start: 4, End: 7},
		"m.ass":   {Start: 2, End: 5},
		"m-ass":   {Start: 2, End: 5},
		"m ass":   {Start: 2, End: 5},
		"m_a55":   {Start: 2, End: 5},
		"m_a_s_s": {Start: 2, End: 7},
	} {
		d := expectAction(t, tok, nick, rule.Block)
		if len(d.Findings) != 1 || d.Findings[0].Span != span {
			t.Errorf("Check(%q): want one finding with span %v, got %+v", nick, span, d.Findings)
		}
	}
	// With "ass" as a whole word these never match: "m" before "ass" is
	// no boundary, and neither is an invisible character.
	for _, nick := range []string{"mass", "Mass", "massive", "m4ss", "m\u200bass"} {
		expectAction(t, tok, nick, rule.None)
	}

	// With "ass" as a substring the allow rule decides.
	sub := allowGuard(t, rule.Contains)
	// "mAss" has a lower-to-upper change inside the allowed word, but the
	// allowed word is the whole nickname, so it still stands as a word (see
	// TestCheckAllowCaseChange).
	for _, nick := range []string{"mass", "Mass", "MASS", "maass", "massive", "m4ss", "m@ss", "mAss"} {
		expectAction(t, sub, nick, rule.None)
	}
	for nick, span := range map[string]nickguard.Span{
		"m_ass":      {Start: 2, End: 5},
		"m\u200bass": {Start: 2, End: 5},
		"m_a_s_s":    {Start: 2, End: 7},
		"m_a55":      {Start: 2, End: 5},
	} {
		d := expectAction(t, sub, nick, rule.Block)
		if len(d.Findings) != 1 || d.Findings[0].Span != span {
			t.Errorf("Check(%q): want one finding with span %v, got %+v", nick, span, d.Findings)
		}
	}
}

// The capital that sets a blocked word off in camelCase may also cut an
// allow-listed word around it. An ALLOW match with a lower-case letter
// followed by an upper-case one inside (real letters, read through
// lookalikes) counts only when it stands as a word itself: it must pass the
// word-boundary test at both of its edges. "TomAss" is no "mass" ("o|m" is
// no boundary), while "mAss" and "TomClAss" are. Without a case change
// inside, an allow match still works inside longer words ("BigMassive").
//
// An edge run of the allow match counts only the repeats the pattern needs
// next to the rest of the word, so the "m" of "Tom" does not join the "Mass"
// of "TomMass", while the extra "m" of "TommAss" stays outside the scanned
// part and leaves the change "mA" inside it. A single-run pattern scans the
// last repeats its run needs. The edges are then tested on the scanned part
// extended over the extra repeats of its end runs that keep the case of the
// adjacent scanned letter: "mmAss" and "mAsss" stand as words, while in
// "TommAss" the edge is "o|m", in "MmAss" it is "M|m" and in "mAsSs" it is
// "S|s", none of them a boundary.
func TestCheckAllowCaseChange(t *testing.T) {
	for _, mode := range []rule.MatchMode{rule.Token, rule.Contains} {
		g := allowGuard(t, mode)
		for nick, span := range map[string]nickguard.Span{
			"TomAss":   {Start: 3, End: 6},
			"tomAss":   {Start: 3, End: 6},
			"TommAss":  {Start: 4, End: 7},
			"tomMmAss": {Start: 5, End: 8},
			"massAss":  {Start: 4, End: 7},
			"MassAss":  {Start: 4, End: 7},
			"xmAss":    {Start: 2, End: 5},
			"xm4Ss":    {Start: 2, End: 5}, // lookalike 4: m, then S
			"mAsSs":    {Start: 1, End: 5}, // "S|s" stops the extension
			"MmAss":    {Start: 2, End: 5}, // "M|m" stops the extension
		} {
			d := expectAction(t, g, nick, rule.Block)
			if len(d.Findings) != 1 || d.Findings[0].Span != span {
				t.Errorf("%s: Check(%q): want one finding with span %v, got %+v", mode, nick, span, d.Findings)
			}
		}
		for _, nick := range []string{
			"mass", "Mass", "MASS", "MAss", "Massive", "TomMass", "tomMass", "TomMasS", "BigMassive",
			"Class", "CLASS", "mAss", "m4Ss", "ClAss", "Tom_ClAss", "TomClAss",
			// Extra repeats of an end letter in the same case belong to
			// the word whose edges are tested.
			"mmAss", "Tom_mmAss", "mAsss", "mAssss", "ClAsss", "CCllAss",
		} {
			expectAction(t, g, nick, rule.None)
		}
	}
	// "mAssx": the allow match has no right boundary ("s|x"), so it does
	// not count; "Ass" has none either, so only a substring rule finds it.
	expectAction(t, allowGuard(t, rule.Token), "mAssx", rule.None)
	d := expectAction(t, allowGuard(t, rule.Contains), "mAssx", rule.Block)
	if len(d.Findings) != 1 || d.Findings[0].Span != (nickguard.Span{Start: 1, End: 4}) {
		t.Errorf("Check(%q): want one finding with span [1,4), got %+v", "mAssx", d.Findings)
	}
}

// A candidate rejected by a boundary between two real letters ("class"
// for "ass", "HelloWorld" for "low") costs no allocation: Check allocates
// as much as for a nickname of the same shape with no candidate at all,
// measured in the same process so that the figure does not depend on the
// Go version.
func TestCheckAllocsWithoutLookalikes(t *testing.T) {
	g := guardWith(t,
		r("ass", rule.Token, rule.Block, "profanity", ""),
		r("low", rule.Token, rule.Block, "profanity", ""),
	)
	for nick, baseline := range map[string]string{
		"class":      "cross",
		"HelloWorld": "HellaWorld",
	} {
		for _, n := range []string{nick, baseline} {
			if d := g.Check(n); d.Action != rule.None {
				t.Fatalf("Check(%q) = %s, want NONE", n, d.Action)
			}
		}
		want := testing.AllocsPerRun(100, func() { g.Check(baseline) })
		if got := testing.AllocsPerRun(100, func() { g.Check(nick) }); got > want {
			t.Errorf("Check(%q): %v allocations, want at most %v (as for %q)", nick, got, want, baseline)
		}
	}
}

// Letters spelled out one by one, including doubled letters, still match
// Token rules; mixed pieces do not.
func TestCheckSpelledOutRepeats(t *testing.T) {
	g := guardWith(t,
		r("ass", rule.Token, rule.Block, "profanity", ""),
		r("ssa", rule.Token, rule.Block, "profanity", ""),
		r("fuck", rule.Token, rule.Block, "profanity", ""),
		r("мудак", rule.Token, rule.Block, "abuse", "t"),
		r("админ", rule.Exact, rule.Reserved, "impersonation", "t"),
	)
	for _, nick := range []string{
		"a_s_s", "a s s", "a.s.s", "f_u_c_k", "a_s_s_s",
		// A piece of one repeated letter counts as one letter.
		"a_ss", "f_uu_c_k", "м_уу_д_а_к",
	} {
		expectAction(t, g, nick, rule.Block)
	}
	for _, nick := range []string{"as_s", "kis_sa", "as", "a_s", "class_s"} {
		expectAction(t, g, nick, rule.None)
	}

	// The edge run is cut to the fewest pieces that hold the doubled
	// letter, so the next word sharing that letter stays outside.
	for nick, span := range map[string]nickguard.Span{
		"a_s_s_sucker":   {Start: 0, End: 5},
		"a_s_s_s_sucker": {Start: 0, End: 5},
		"ass_sucker":     {Start: 0, End: 3},
		"kiss_s_s_a":     {Start: 5, End: 10},
		"kiss_ssa":       {Start: 5, End: 8},
	} {
		d := expectAction(t, g, nick, rule.Block)
		if len(d.Findings) != 1 || d.Findings[0].Span != span {
			t.Errorf("Check(%q): want one finding with span %v, got %+v", nick, span, d.Findings)
		}
	}
	// "asss" is a word of its own (like "asssss"); the trailing "s" is
	// another word.
	expectAction(t, g, "asss_s", rule.Block)
	expectAction(t, g, "а_д_м_и_н", rule.Reserved)

	// A neighbouring word that shares the edge letter does not hide a
	// Token match, and the span stays on the word.
	g = newGuard(t)
	for nick, span := range map[string]nickguard.Span{
		"анал_лох":  {Start: 0, End: 4},
		"Анал_Лох":  {Start: 0, End: 4},
		"мудак_к":   {Start: 0, End: 5},
		"а_аанал":   {Start: 2, End: 7},
		"бяка_анал": {Start: 5, End: 9},
	} {
		d := expectAction(t, g, nick, rule.Block)
		if len(d.Findings) != 1 || d.Findings[0].Span != span {
			t.Errorf("Check(%q): want one finding with span %v, got %+v", nick, span, d.Findings)
		}
	}

	c := guardWith(t, r("ass", rule.Contains, rule.Block, "profanity", ""))
	expectAction(t, c, "as_s", rule.Block)
	expectAction(t, c, "as", rule.None)
}

func TestCheckSpanAndView(t *testing.T) {
	g := newGuard(t)
	d := expectAction(t, g, "xX_ХуЙ_Xx", rule.Block)
	if len(d.Findings) != 1 {
		t.Fatalf("want one finding, got %+v", d.Findings)
	}
	f := d.Findings[0]
	if f.Span != (nickguard.Span{Start: 3, End: 6}) || f.View != "cyr" || f.Pack != "t" ||
		f.Rule == nil || f.Rule.Pattern != "хуй" || f.Category != "profanity" {
		t.Fatalf("unexpected finding %+v", f)
	}
	if d.Nick != "xX_ХуЙ_Xx" {
		t.Fatalf("Nick = %q", d.Nick)
	}
}

func TestCheckAllowList(t *testing.T) {
	g := newGuard(t)
	d := expectAction(t, g, "оскорблять_хуй", rule.Block)
	if len(d.Findings) != 1 || d.Findings[0].Rule.Pattern != "хуй" {
		t.Fatalf("want only the хуй finding, got %+v", d.Findings)
	}
}

func TestCheckOrder(t *testing.T) {
	g := newGuard(t)
	d := expectAction(t, g, "казино_хуй", rule.Block)
	if len(d.Findings) != 2 || d.Findings[0].Action != rule.Block || d.Findings[1].Action != rule.Review {
		t.Fatalf("want Block then Review, got %+v", d.Findings)
	}
}

// Review Focus 1: empty and separator-only nicknames.
func TestCheckEmpty(t *testing.T) {
	g := newGuard(t)
	for _, nick := range []string{"", "___", "   "} {
		d := expectAction(t, g, nick, rule.None)
		if len(d.Findings) != 0 {
			t.Errorf("Check(%q): want no findings, got %+v", nick, d.Findings)
		}
	}
}

// Review Focus 2: degenerate patterns are dropped and do not match.
func TestCheckDegeneratePatterns(t *testing.T) {
	p := testPack()
	p.Rules = []rule.Rule{
		r("_", rule.Token, rule.Block, "profanity", "t"),
		r("ъ", rule.Token, rule.Block, "profanity", "t"),
		r("a", rule.Contains, rule.Block, "profanity", ""),
	}
	g, err := nickguard.New(nickguard.WithPacks(p))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	expectAction(t, g, "банан", rule.None)
}

// Review Focus 3: a long nickname is checked in linear time.
func TestCheckLongNick(t *testing.T) {
	g := newGuard(t)
	nick := strings.Repeat("ab_", 33334)
	start := time.Now()
	d := g.Check(nick)
	if el := time.Since(start); el > maskedTimeLimit {
		t.Errorf("Check of %d runes took %v, want under %v", len([]rune(nick)), el, maskedTimeLimit)
	}
	if d.Action != rule.None {
		t.Errorf("Action = %s, want NONE", d.Action)
	}
}

func TestMask(t *testing.T) {
	g := newGuard(t)
	d := g.Check("xX_ХуЙ_Xx")
	tests := []struct {
		mode nickguard.MaskMode
		want string
	}{
		{nickguard.MaskAll, "xX_***_Xx"},
		{nickguard.MaskKeepFirst, "xX_Х**_Xx"},
		{nickguard.MaskKeepFirstLast, "xX_Х*Й_Xx"},
	}
	for _, tt := range tests {
		if got := d.Mask(tt.mode, '*'); got != tt.want {
			t.Errorf("Mask(%d) = %q, want %q", tt.mode, got, tt.want)
		}
	}
	if got := g.Check("привет").Mask(nickguard.MaskAll, '*'); got != "привет" {
		t.Errorf("Mask without findings = %q", got)
	}
}

// policyPack adds a Review rule that only the lat view can see ("shuhu")
// and limits the lat view.
func policyPack() nickguard.Pack {
	p := testPack()
	p.Rules = append(p.Rules, r("шуху", rule.Token, rule.Review, "advertising", "t"))
	p.Policies = map[string]nickguard.ViewPolicy{
		"lat": {Actions: []rule.Action{rule.Block, rule.Reserved}, MinContains: 4},
	}
	return p
}

func TestViewPolicy(t *testing.T) {
	// Without restrictions the lat view catches both.
	plain := testPack()
	plain.Rules = policyPack().Rules
	g, err := nickguard.New(nickguard.WithPacks(plain))
	if err != nil {
		t.Fatal(err)
	}
	expectAction(t, g, "shuhu", rule.Review)
	expectAction(t, g, "hui", rule.Block)

	g, err = nickguard.New(nickguard.WithPacks(policyPack()))
	if err != nil {
		t.Fatal(err)
	}
	expectAction(t, g, "shuhu", rule.None) // Review is not allowed in lat
	expectAction(t, g, "hui", rule.None)   // CONTAINS of three runes is too short
	expectAction(t, g, "хуй", rule.Block)  // the cyr view is not restricted

	g, err = nickguard.New(nickguard.WithPacks(policyPack()),
		nickguard.WithViewPolicy("t", "lat", nickguard.ViewPolicy{}))
	if err != nil {
		t.Fatal(err)
	}
	expectAction(t, g, "shuhu", rule.Review)
	expectAction(t, g, "hui", rule.Block)
}

func TestNewErrors(t *testing.T) {
	cases := map[string][]nickguard.Option{
		"unknown view":    {nickguard.WithPacks(testPack()), nickguard.WithViewPolicy("t", "nope", nickguard.ViewPolicy{})},
		"unknown pack":    {nickguard.WithViewPolicy("zz", "lat", nickguard.ViewPolicy{})},
		"duplicate pack":  {nickguard.WithPacks(testPack(), testPack())},
		"no language":     {nickguard.WithPacks(nickguard.Pack{Name: "x"})},
		"no name":         {nickguard.WithPacks(nickguard.Pack{Language: testLang})},
		"bad category":    {nickguard.WithCategories("a*b")},
		"empty category":  {nickguard.WithoutCategories("")},
		"bad action pat.": {nickguard.WithCategoryAction("", rule.Review)},
	}
	for name, opts := range cases {
		if _, err := nickguard.New(opts...); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if _, err := nickguard.New(); err != nil {
		t.Errorf("New without options: %v", err)
	}
}

type fixedCheck struct{ findings []nickguard.Finding }

func (c fixedCheck) Check(*nickguard.Input) []nickguard.Finding {
	return append([]nickguard.Finding(nil), c.findings...)
}

func TestCustomCheck(t *testing.T) {
	custom := fixedCheck{findings: []nickguard.Finding{{Code: "custom.x", Action: rule.Block}}}
	g := newGuard(t, nickguard.WithChecks(custom))

	d := expectAction(t, g, "казино", rule.Block)
	if len(d.Findings) != 2 || d.Findings[0].Code != "custom.x" || d.Findings[1].Code != "rule.match" {
		t.Fatalf("казино: want custom.x then rule.match, got %+v", d.Findings)
	}
	d = expectAction(t, g, "хуй", rule.Block)
	if len(d.Findings) != 2 || d.Findings[0].Code != "rule.match" || d.Findings[1].Code != "custom.x" {
		t.Fatalf("хуй: want rule.match then custom.x, got %+v", d.Findings)
	}
}

func TestCustomCheckInput(t *testing.T) {
	var got *nickguard.Input
	g := newGuard(t, nickguard.WithChecks(checkFunc(func(in *nickguard.Input) []nickguard.Finding {
		got = in
		return nil
	})))
	g.Check("Xy\xff")
	if got == nil {
		t.Fatal("check was not called")
	}
	if got.Nick != "Xy\xff" || !got.Invalid || string(got.Orig) != "Xy�" {
		t.Fatalf("unexpected input %+v", got)
	}
	if len(got.Views) != 2 || got.Views[0].Pack != "t" || got.Views[0].View != "cyr" || got.Views[1].View != "lat" {
		t.Fatalf("unexpected views %+v", got.Views)
	}
	// U+FFFD is not a letter, so it is removed as a separator.
	if string(got.Views[0].Text.Runes) != "ху" {
		t.Fatalf("cyr runes = %q", string(got.Views[0].Text.Runes))
	}
}

type checkFunc func(*nickguard.Input) []nickguard.Finding

func (f checkFunc) Check(in *nickguard.Input) []nickguard.Finding { return f(in) }

// Findings equal on action, code kind and span keep the WithChecks order.
func TestFindingsStableOrder(t *testing.T) {
	first := fixedCheck{findings: []nickguard.Finding{{Code: "custom.b", Action: rule.Block, Span: nickguard.Span{Start: 0, End: 2}}}}
	second := fixedCheck{findings: []nickguard.Finding{{Code: "custom.a", Action: rule.Block, Span: nickguard.Span{Start: 0, End: 2}}}}
	g := newGuard(t, nickguard.WithChecks(first, second))
	for i := 0; i < 20; i++ {
		d := g.Check("привет")
		if len(d.Findings) != 2 || d.Findings[0].Code != "custom.b" || d.Findings[1].Code != "custom.a" {
			t.Fatalf("want custom.b then custom.a, got %+v", d.Findings)
		}
	}
}

func TestConcurrentCheck(t *testing.T) {
	g := newGuard(t)
	nicks := map[string]rule.Action{
		"хуй": rule.Block, "казино": rule.Review, "админ": rule.Reserved,
		"оскорблять": rule.None, "assassin": rule.None, "big_ass": rule.Block,
	}
	var wg sync.WaitGroup
	errs := make(chan string, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				for nick, want := range nicks {
					if got := g.Check(nick).Action; got != want {
						select {
						case errs <- nick + ": " + got.String():
						default:
						}
						return
					}
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

// With the real English pack a match made only of digits is a number and
// passes; a match with a letter or a symbol lookalike in it is a word.
func TestCheckDigitsOnlyMatchIsNumber(t *testing.T) {
	g, err := nickguard.New(nickguard.WithPacks(en.Pack()))
	if err != nil {
		t.Fatal(err)
	}
	for _, nick := range []string{"455", "ivan_455", "user-455", "k_7175", "8008", "Max19455"} {
		expectAction(t, g, nick, rule.None)
	}
	for _, nick := range []string{"a55", "4ss", "@$$", "a$$", "5hit", "sh1t", "a_5_5"} {
		expectAction(t, g, nick, rule.Block)
	}
}

// numberPack returns a pack with a letter view that folds digits into
// letters and a view of number codes, with the codes 228 and 1488 and one
// letter rule.
func numberPack() nickguard.Pack {
	return nickguard.Pack{
		Name: "n",
		Language: &normalize.Language{
			Code: "n",
			Views: []normalize.View{
				{Name: "cyr", Map: map[rune]string{'2': "г", '8': "в", '1': "и", '4': "ч", '5': "с", '0': "о"}},
				{Name: "num"},
			},
		},
		Policies: map[string]nickguard.ViewPolicy{"num": {Numbers: true}},
		Rules: []rule.Rule{
			r("228", rule.Token, rule.Block, "drugs", "n"),
			r("1488", rule.Token, rule.Block, "hate", "n"),
			r("сос", rule.Token, rule.Block, "abuse", "n"),
		},
		Categories: []nickguard.Category{{Name: "drugs"}, {Name: "hate"}, {Name: "abuse"}},
	}
}

// A rule whose pattern is a number is a code: it enters only the views of
// number codes, where it matches a whole number, with no digit next to it.
func TestCheckNumberCodes(t *testing.T) {
	g, err := nickguard.New(nickguard.WithPacks(numberPack()))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, nick := range []string{
		"228", "ivan228", "Ivan_228", "228ivan", "xX228Xx", "vasya-228", "(228)", "228_228", "ivan_228", "228_ivan",
		"1488", "ivan1488", "14_88", "14-88", "14.88", "14 88", "Ivan.14.88",
		"ivan_14_88", "14_88_ivan", "xX14-88Xx", "ivan14_88", "14\u200b_88",
	} {
		d := g.Check(nick)
		ok := d.Action == rule.Block && len(d.Findings) > 0
		for _, f := range d.Findings {
			ok = ok && f.View == "num"
		}
		if !ok {
			t.Errorf("Check(%q) = %s with findings %+v, want BLOCK from num only", nick, d.Action, d.Findings)
		}
	}
	for _, nick := range []string{
		"1228", "2280", "22800", "12281", "user2289", "14880", "21488", "2024", "1988", "88", "28", "22",
		"2288", "2228", "14888", "11488",
		// A split code: every group has two digits or more and stands alone.
		"2.28", "22_8", "2_2_8", "v2.2.8", "1_488", "148_8", "1_4_8_8",
		"12.14.88", "14.88.2000", "01-14-88", "14_88_1", "1_14_88", "8-14-88",
		"ггв", "ичвв", // the codes do not enter the letter view
		"505", // a letter rule matched only by digits is still a number
	} {
		if d := g.Check(nick); d.Action != rule.None {
			t.Errorf("Check(%q) = %s with findings %+v, want NONE", nick, d.Action, d.Findings)
		}
	}
	// A contiguous code keeps its simple rule even inside a chain of groups:
	// "228" is caught in a phone-like number, the split "14-88" is not.
	if d := g.Check("+7-999-228-14-88"); len(d.Findings) != 1 || d.Findings[0].Rule.Pattern != "228" {
		t.Errorf("Check(+7-999-228-14-88): findings %+v, want only 228", d.Findings)
	}
	if d := g.Check("с0с"); d.Action != rule.Block {
		t.Errorf("Check(с0с) = %s, want BLOCK", d.Action)
	}
}

// Without a view of number codes a code rule enters no view.
func TestCheckNumberCodesNeedTheirView(t *testing.T) {
	p := numberPack()
	p.Policies = nil
	g, err := nickguard.New(nickguard.WithPacks(p))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, nick := range []string{"228", "ггв", "ivan228"} {
		if d := g.Check(nick); d.Action != rule.None {
			t.Errorf("Check(%q) = %s with findings %+v, want NONE", nick, d.Action, d.Findings)
		}
	}
}
