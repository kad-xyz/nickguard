package nickguard_test

import (
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/kad-xyz/nickguard"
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
	cat := func(name string) nickguard.Category { return nickguard.Category{Name: name, Default: true} }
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

// Letters spelled out one by one, including doubled letters, still match
// Token rules; mixed pieces do not.
// A lower-case letter followed by an upper-case one is a word boundary on
// either edge of a match; upper followed by lower is not.
func TestCheckCaseBoundary(t *testing.T) {
	g := guardWith(t,
		r("fuck", rule.Token, rule.Block, "profanity", ""),
		r("хуй", rule.Token, rule.Block, "profanity", "t"),
		r("shit", rule.Token, rule.Block, "profanity", ""),
		r("cunt", rule.Token, rule.Block, "profanity", ""),
		r("ass", rule.Suffix, rule.Block, "profanity", ""),
	)
	for nick, span := range map[string]nickguard.Span{
		"fuckYou":     {Start: 0, End: 4},
		"FuckYou":     {Start: 0, End: 4},
		"хуйМоржовый": {Start: 0, End: 3},
		"ShitHappens": {Start: 0, End: 4},
		"assKing":     {Start: 0, End: 3},
		"BigFuck":     {Start: 3, End: 7},
		"bigFuckYou":  {Start: 3, End: 7},
		"fuck1":       {Start: 0, End: 4},
		"fuckх":       {Start: 0, End: 4},
	} {
		d := expectAction(t, g, nick, rule.Block)
		if len(d.Findings) != 1 || d.Findings[0].Span != span {
			t.Errorf("Check(%q): want one finding with span %v, got %+v", nick, span, d.Findings)
		}
	}
	for _, nick := range []string{"Scunthorpe", "FUCKing", "fucking", "Fucking", "SHITty", "mefuck", "хуйня"} {
		expectAction(t, g, nick, rule.None)
	}
}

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
	if el := time.Since(start); el > 200*time.Millisecond {
		t.Errorf("Check of %d runes took %v, want under 200ms", len([]rune(nick)), el)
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
