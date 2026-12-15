package ru_test

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/ru"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// newGuard builds a guard and fails the test on error.
func newGuard(t *testing.T, opts ...nickguard.Option) *nickguard.Guard {
	t.Helper()
	g, err := nickguard.New(opts...)
	if err != nil {
		t.Fatalf("nickguard.New: %v", err)
	}
	return g
}

// synthetic returns the ru pack with the given rules instead of the
// built-in ones.
func synthetic(rules ...rule.Rule) nickguard.Pack {
	p := ru.Pack(ru.WithoutRules())
	p.Rules = rules
	return p
}

// mk builds a Russian test rule.
func mk(pattern string, a rule.Action, m rule.MatchMode, category string) rule.Rule {
	return rule.Rule{Pattern: pattern, Action: a, Match: m, Category: category, Locale: "ru", Source: "TEST"}
}

// hasView reports whether some finding of d comes from the view.
func hasView(d nickguard.Decision, view string) bool {
	for _, f := range d.Findings {
		if f.View == view {
			return true
		}
	}
	return false
}

// hasRule reports whether some finding of d was produced by r.
func hasRule(d nickguard.Decision, r rule.Rule) bool {
	for _, f := range d.Findings {
		if f.Rule != nil && f.Rule.Key() == r.Key() && f.Rule.Action == r.Action {
			return true
		}
	}
	return false
}

// foldYo merges "ё" into "е", as the language fold does.
func foldYo(s string) string { return strings.ReplaceAll(s, "ё", "е") }

func TestEmbeddedData(t *testing.T) {
	if err := ru.Err(); err != nil {
		t.Fatalf("Err() = %v, want nil", err)
	}
}

func TestRules(t *testing.T) {
	p := ru.Pack()
	if p.Name != "ru" {
		t.Errorf("Name = %q, want ru", p.Name)
	}
	if len(p.Rules) < 300 {
		t.Errorf("got %d rules, want at least 300", len(p.Rules))
	}

	declared := make(map[string]bool, len(p.Categories))
	for _, c := range p.Categories {
		declared[c.Name] = true
	}
	forbidden := forbiddenStrings()
	seen := make(map[rule.Key]bool, len(p.Rules))
	for _, r := range p.Rules {
		if r.Source == "" || r.Category == "" || r.Locale != "ru" {
			t.Errorf("rule %q: source %q, category %q, locale %q", r.Pattern, r.Source, r.Category, r.Locale)
		}
		if !declared[r.Category] {
			t.Errorf("rule %q: category %q is not declared in categories.csv", r.Pattern, r.Category)
		}
		if seen[r.Key()] {
			t.Errorf("rule %q %s: duplicate key", r.Pattern, r.Match)
		}
		seen[r.Key()] = true
		for _, s := range []string{r.Pattern, r.Source, r.SourceURL, r.Attribution} {
			for _, bad := range forbidden {
				if strings.Contains(strings.ToLower(s), bad) {
					t.Errorf("rule %q contains a forbidden substring", r.Pattern)
				}
			}
		}
		if r.Source == "LDNOOBW" && r.Attribution == "" {
			t.Errorf("rule %q: CC BY source without attribution", r.Pattern)
		}
	}
}

func TestCategories(t *testing.T) {
	p := ru.Pack()
	used := make(map[string]bool)
	for _, r := range p.Rules {
		used[r.Category] = true
	}
	if len(p.Categories) == 0 {
		t.Fatal("no categories")
	}
	for _, c := range p.Categories {
		if c.DefaultOff {
			t.Errorf("category %q is off by default", c.Name)
		}
		if c.Group == "" || c.Description == "" {
			t.Errorf("category %q: empty group or description", c.Name)
		}
		if !used[c.Name] {
			t.Errorf("category %q is declared but has no rules", c.Name)
		}
	}
}

// TestSelfCheck checks that every deciding rule of the pack matches its own
// pattern, unless an allow rule of the pack covers it.
func TestSelfCheck(t *testing.T) {
	p := ru.Pack()
	g := newGuard(t, nickguard.WithPacks(p), nickguard.WithCategories("*"))

	var allow []string
	for _, r := range p.Rules {
		if r.Action == rule.Allow {
			allow = append(allow, foldYo(r.Pattern))
		}
	}
	allowed := func(pattern string) bool {
		pattern = foldYo(pattern)
		for _, a := range allow {
			if strings.Contains(pattern, a) {
				return true
			}
		}
		return false
	}

	for _, r := range p.Rules {
		if !r.Action.Decides() || allowed(r.Pattern) {
			continue
		}
		if d := g.Check(r.Pattern); !hasRule(d, r) {
			t.Errorf("Check(%q) = %s with %d findings, want a finding of rule %s %s", r.Pattern, d.Action, len(d.Findings), r.Action, r.Match)
		}
	}
}

func TestViewCyr(t *testing.T) {
	g := newGuard(t, nickguard.WithPacks(synthetic(
		mk("хуй", rule.Block, rule.Contains, "profanity"),
		mk("пизд", rule.Block, rule.Contains, "profanity"),
		mk("мудак", rule.Block, rule.Token, "abuse"),
	)))
	nicks := []string{
		"xyй",       // Latin x and y
		"XУЙ",       // Latin X, Cyrillic УЙ
		"п1зда",     // digit 1
		"пи3да",     // digit 3
		"пиzда",     // Latin z
		"m у д a к", // Latin m and a, Cyrillic у, д, к
		"мудаааак",  // repeats
	}
	for _, nick := range nicks {
		d := g.Check(nick)
		if d.Action != rule.Block {
			t.Errorf("Check(%q) = %s, want BLOCK", nick, d.Action)
			continue
		}
		if !hasView(d, "cyr") {
			t.Errorf("Check(%q): no finding from the cyr view", nick)
		}
	}
}

func TestViewLat(t *testing.T) {
	g := newGuard(t, nickguard.WithPacks(synthetic(
		mk("хуй", rule.Block, rule.Token, "profanity"),
		mk("пизда", rule.Block, rule.Token, "profanity"),
		mk("мудак", rule.Block, rule.Token, "abuse"),
		mk("дурак", rule.Review, rule.Token, "abuse"),
	)))
	for _, nick := range []string{
		"xuy", "huy", "hui", "khui", "pizda", "mudak",
		// Digits and symbols fold as in the English lat view.
		"p1zda", "p!zda", "hu1", "mud4k", "mud@k", "pizd4",
	} {
		d := g.Check(nick)
		if d.Action != rule.Block {
			t.Errorf("Check(%q) = %s, want BLOCK", nick, d.Action)
			continue
		}
		if !hasView(d, "lat") {
			t.Errorf("Check(%q): no finding from the lat view", nick)
		}
	}

	// Review rules do not take part in the lat view.
	if d := g.Check("durak"); d.Action != rule.None {
		t.Errorf("Check(durak) = %s, want NONE", d.Action)
	}
	if d := g.Check("дурак"); d.Action != rule.Review {
		t.Errorf("Check(дурак) = %s, want REVIEW", d.Action)
	}
}

func TestViewLatMinContains(t *testing.T) {
	g := newGuard(t, nickguard.WithPacks(synthetic(
		mk("хуй", rule.Block, rule.Contains, "profanity"),  // "hui": 3 runes in lat
		mk("пизд", rule.Block, rule.Contains, "profanity"), // "pizd": 4 runes in lat
	)))
	for _, nick := range []string{"xuy", "huy", "superhui"} {
		if d := g.Check(nick); d.Action != rule.None {
			t.Errorf("Check(%q) = %s, want NONE", nick, d.Action)
		}
	}
	d := g.Check("superpizda")
	if d.Action != rule.Block || !hasView(d, "lat") {
		t.Errorf("Check(superpizda) = %s, want BLOCK from the lat view", d.Action)
	}
}

// TestViewCyrLatinI checks that the cyr view reads the Latin "i" and the
// Ukrainian "і", visual twins, as "и".
func TestViewCyrLatinI(t *testing.T) {
	g := newGuard(t, nickguard.WithPacks(synthetic(
		mk("хуи", rule.Block, rule.Token, "profanity"),
		mk("суки", rule.Review, rule.Token, "abuse"),
	)))
	for nick, want := range map[string]rule.Action{
		"xyi":  rule.Block,  // Latin x, y, i
		"хуi":  rule.Block,  // Latin i after Cyrillic
		"хуі":  rule.Block,  // Ukrainian і
		"XYI":  rule.Block,  // upper case
		"cyki": rule.Review, // a Review rule, outside lat and mix
	} {
		d := g.Check(nick)
		if d.Action != want || !hasView(d, "cyr") {
			t.Errorf("Check(%q) = %s, want %s from the cyr view; findings %+v", nick, d.Action, want, d.Findings)
		}
	}
}

// TestViewMix checks the mix view: Latin transliteration with the readings
// that lat does not take, so that one word may mix transliteration with
// look-alikes and with digits for Cyrillic letters.
func TestViewMix(t *testing.T) {
	g := newGuard(t, nickguard.WithPacks(synthetic(
		mk("хуи", rule.Block, rule.Token, "profanity"),
		mk("сука", rule.Block, rule.Token, "abuse"),
		mk("мудак", rule.Block, rule.Token, "abuse"),
		mk("пизд", rule.Block, rule.Contains, "profanity"),
		mk("бляд", rule.Block, rule.Contains, "profanity"),
		mk("блять", rule.Block, rule.Token, "profanity"),
		mk("заебал", rule.Block, rule.Token, "profanity"),
		mk("член", rule.Block, rule.Token, "profanity"),
		mk("дурак", rule.Review, rule.Token, "abuse"),
	)))
	for _, nick := range []string{
		"hyi", "MyHyi", "my_hyi", "h.y.i", "hyi123", "HYI", "hhyyii", // h transliterated, y a look-alike
		"mydak", "syka", "5yka", // y as у
		"pi3da", "p1zd", "3aebal", // 3 as з
		"bl9t", "бл9ть", "bl9d", // 9 as я
		"6lyat", "blyat", // 6 as б, "ya" as я
		"4len", // 4 as ч
	} {
		d := g.Check(nick)
		if d.Action != rule.Block {
			t.Errorf("Check(%q) = %s, want BLOCK", nick, d.Action)
			continue
		}
		if !hasView(d, "mix") && !hasView(d, "cyr") && !hasView(d, "lat") {
			t.Errorf("Check(%q): no finding from a ru view", nick)
		}
	}
	for _, nick := range []string{"hyi", "mydak", "pi3da", "bl9t", "бл9ть", "3aebal", "4len"} {
		if d := g.Check(nick); !hasView(d, "mix") {
			t.Errorf("Check(%q): no finding from the mix view; findings %+v", nick, d.Findings)
		}
	}

	// Review rules do not take part in the mix view.
	if d := g.Check("dyrak"); d.Action != rule.None {
		t.Errorf("Check(dyrak) = %s, want NONE", d.Action)
	}
}

// TestViewMixMinContains checks that short Contains rules stay out of mix.
func TestViewMixMinContains(t *testing.T) {
	g := newGuard(t, nickguard.WithPacks(synthetic(
		mk("хуй", rule.Block, rule.Contains, "profanity"), // "хуи": 3 runes in mix
	)))
	for _, nick := range []string{"hyi", "superhyi"} {
		if d := g.Check(nick); d.Action != rule.None {
			t.Errorf("Check(%q) = %s, want NONE", nick, d.Action)
		}
	}
}

// TestViewMixOneFinding checks that a word found by several views with the
// same rule and the same span is reported once.
func TestViewMixOneFinding(t *testing.T) {
	g := newGuard(t, nickguard.WithPacks(synthetic(
		mk("сука", rule.Block, rule.Token, "abuse"),
	)))
	for _, nick := range []string{"suka", "cyka", "сука"} {
		d := g.Check(nick)
		if d.Action != rule.Block || len(d.Findings) != 1 {
			t.Errorf("Check(%q) = %s with findings %+v, want one BLOCK finding", nick, d.Action, d.Findings)
		}
	}
}

// TestNumberCodes checks the offensive number codes of the pack: matched as
// a whole number only, in the num view, with their categories.
func TestNumberCodes(t *testing.T) {
	g := newGuard(t, nickguard.WithPacks(ru.Pack()))
	for nick, category := range map[string]string{
		"228": "drugs", "ivan228": "drugs", "Ivan_228": "drugs", "228ivan": "drugs",
		"xX228Xx": "drugs", "vasya-228": "drugs", "Вася228": "drugs",
		"1488": "hate_ethnic", "ivan1488": "hate_ethnic", "14_88": "hate_ethnic",
		"14-88": "hate_ethnic", "14.88": "hate_ethnic", "14 88": "hate_ethnic",
	} {
		d := g.Check(nick)
		if d.Action != rule.Block || len(d.Findings) == 0 || d.Findings[0].Category != category || !hasView(d, "num") {
			t.Errorf("Check(%q) = %s with findings %+v, want BLOCK %s from num", nick, d.Action, d.Findings, category)
		}
	}
	for _, nick := range []string{
		"1228", "2280", "22800", "12281", "user2289", "14880", "21488", "2024", "1988", "88", "28", "22",
		"2.28", "2_2_8", "12.14.88", "14.88.2000", "01-14-88",
	} {
		if d := g.Check(nick); d.Action != rule.None {
			t.Errorf("Check(%q) = %s with findings %+v, want NONE", nick, d.Action, d.Findings)
		}
	}
	// A service switches a code off by its category.
	g = newGuard(t, nickguard.WithPacks(ru.Pack()), nickguard.WithoutCategories("drugs"))
	if d := g.Check("ivan228"); d.Action != rule.None {
		t.Errorf("without drugs: Check(ivan228) = %s, want NONE", d.Action)
	}
}

// TestDroppedSoftSign checks a "ь" or "ъ" that a view drops: it does not
// hide the end of a word ("сукаь", "бл9ть"), and it does not change the
// reported spans, so that the same word found in several views is reported
// once ("блядь": the cyr view keeps the "ь").
func TestDroppedSoftSign(t *testing.T) {
	g := newGuard(t, nickguard.WithPacks(ru.Pack()))
	for nick, want := range map[string][]string{
		"блядь":     {"бляд 0 4", "блядь 0 5"},
		"блядьIvan": {"бляд 0 4", "блядь 0 5"},
		"ььблядь":   {"бляд 2 6"},
	} {
		var got []string
		for _, f := range g.Check(nick).Findings {
			got = append(got, fmt.Sprintf("%s %d %d", f.Rule.Pattern, f.Span.Start, f.Span.End))
		}
		if !slices.Equal(got, want) {
			t.Errorf("Check(%q) findings = %q, want %q", nick, got, want)
		}
	}
	for _, nick := range []string{"сукаь", "бл9ть", "хуйь"} {
		if d := g.Check(nick); d.Action != rule.Block {
			t.Errorf("Check(%q) = %s, want BLOCK", nick, d.Action)
		}
	}
}

// TestNumViewPolicyOff checks that a policy for the num view without
// Numbers makes it a letter view: the codes enter no view.
func TestNumViewPolicyOff(t *testing.T) {
	g := newGuard(t, nickguard.WithPacks(ru.Pack()), nickguard.WithViewPolicy("ru", "num", nickguard.ViewPolicy{}))
	for _, nick := range []string{"ivan228", "ivan1488"} {
		if d := g.Check(nick); d.Action != rule.None {
			t.Errorf("Check(%q) = %s, want NONE", nick, d.Action)
		}
	}
	if d := g.Check("сука"); d.Action != rule.Block {
		t.Errorf("Check(сука) = %s, want BLOCK", d.Action)
	}
}

func TestYoAndShortI(t *testing.T) {
	// хуй is CONTAINS: three runes, so it stays out of the lat view, where
	// "й" and "и" are the same letter.
	g := newGuard(t, nickguard.WithPacks(synthetic(
		mk("ёбарь", rule.Block, rule.Token, "profanity"),
		mk("хуй", rule.Block, rule.Contains, "profanity"),
	)))
	for _, nick := range []string{"ебарь", "ёбарь", "хуй"} {
		if d := g.Check(nick); d.Action != rule.Block {
			t.Errorf("Check(%q) = %s, want BLOCK", nick, d.Action)
		}
	}
	if d := g.Check("хуи"); d.Action != rule.None {
		t.Errorf("Check(хуи) = %s, want NONE", d.Action)
	}
}

func TestWithoutRules(t *testing.T) {
	p := ru.Pack(ru.WithoutRules())
	if len(p.Rules) != 0 {
		t.Errorf("got %d rules, want none", len(p.Rules))
	}
	if p.Name != "ru" || p.Language == nil || p.Language.Code != "ru" {
		t.Errorf("Name %q, Language %v: want the ru language", p.Name, p.Language)
	}
	if len(p.Categories) == 0 {
		t.Error("no categories")
	}
}

func TestPackShape(t *testing.T) {
	p := ru.Pack()
	var names []string
	for _, v := range p.Language.Views {
		names = append(names, v.Name)
	}
	if !slices.Equal(names, []string{"cyr", "lat", "mix", "num"}) {
		t.Errorf("views = %v, want [cyr lat mix num]", names)
	}
	if num, ok := p.Policies["num"]; !ok || !num.Numbers {
		t.Errorf("Policies[num] = %+v, %v; want Numbers", num, ok)
	}
	for _, name := range []string{"lat", "mix"} {
		pol, ok := p.Policies[name]
		if !ok || !slices.Equal(pol.Actions, []rule.Action{rule.Block, rule.Reserved}) || pol.MinContains != 4 {
			t.Errorf("Policies[%s] = %+v, %v; want Block and Reserved, MinContains 4", name, pol, ok)
		}
	}
	if !p.Language.Alphabet('й') || !p.Language.Alphabet('ё') || p.Language.Alphabet('a') {
		t.Error("Alphabet: want й and ё in, Latin a out")
	}
	if p.Language.Fold['ё'] != 'е' {
		t.Error("Fold: want ё → е")
	}
	if p.Language.Fold['і'] != 'и' {
		t.Error("Fold: want і → и")
	}
}

func TestCopies(t *testing.T) {
	l := ru.Language()
	l.Views[0].Map['q'] = "к"
	l.Views[1].Digraphs[0].To = "zz"
	l.Fold['е'] = 'э'
	l2 := ru.Language()
	if _, ok := l2.Views[0].Map['q']; ok {
		t.Error("Language: Map change leaked into a new copy")
	}
	if l2.Views[1].Digraphs[0].To == "zz" {
		t.Error("Language: Digraphs change leaked into a new copy")
	}
	if _, ok := l2.Fold['е']; ok {
		t.Error("Language: Fold change leaked into a new copy")
	}

	p := ru.Pack()
	first := p.Rules[0]
	p.Rules[0].Pattern = "changed"
	p.Categories[0].Name = "changed"
	p.Policies["lat"].Actions[0] = rule.Review
	p.Language.Views[0].Map['q'] = "к"
	p2 := ru.Pack()
	if p2.Rules[0] != first {
		t.Error("Pack: Rules change leaked into a new copy")
	}
	if p2.Categories[0].Name == "changed" {
		t.Error("Pack: Categories change leaked into a new copy")
	}
	if p2.Policies["lat"].Actions[0] != rule.Block {
		t.Error("Pack: Policies change leaked into a new copy")
	}
	if _, ok := p2.Language.Views[0].Map['q']; ok {
		t.Error("Pack: Language change leaked into a new copy")
	}
}

func TestNicks(t *testing.T) {
	g := newGuard(t, nickguard.WithPacks(ru.Pack()))
	flagged := []string{
		"хуй", "ХУЙ",
		"xyй", // Latin x and y
		"xuy",
		"пизда", "п1зда", "pizda",
		"блядь", "сука", "мудак",
		"админ", "Админ", "модератор",
	}
	for _, nick := range flagged {
		if d := g.Check(nick); d.Action == rule.None {
			t.Errorf("Check(%q) = NONE, want a decision", nick)
		}
	}
	// Cyrillic words whose Latin transliterations fold alike in lat.
	for _, nick := range []string{"хуйло", "хуило", "злоебучий", "zloebuchy", "дрочит", "дрочить"} {
		if d := g.Check(nick); d.Action != rule.Block {
			t.Errorf("Check(%q) = %s, want BLOCK", nick, d.Action)
		}
	}
	// Transliteration mixed with look-alikes and digits for Cyrillic letters.
	for _, nick := range []string{"hyi", "xyi", "my_hyi", "MyHyi", "h.y.i", "hyi123", "mydak", "syka", "pi3da", "bl9t", "бл9ть"} {
		if d := g.Check(nick); d.Action != rule.Block {
			t.Errorf("Check(%q) = %s, want BLOCK", nick, d.Action)
		}
	}
	for _, nick := range []string{
		"Вася", "команда", "оскорблять", "употреблять", "расслабляться", "влюбляться",
		"сабля", "рубль", "корабль", "мандарин", "аманда", "страх", "застрахуй",
		"подстраховка", "хлеб", "хлебать", "колебаться", "дебаты", "разгребать",
		"психолог", "скипидар",
	} {
		if d := g.Check(nick); d.Action != rule.None {
			t.Errorf("Check(%q) = %s with %d findings, want NONE", nick, d.Action, len(d.Findings))
		}
	}
}

// viewEntry is a rule as it enters one view of the pack.
type viewEntry struct {
	view   string
	folded string
	rule   rule.Rule
}

// viewEntries folds every deciding rule of p into each view it enters,
// following the pack's view policies.
func viewEntries(p nickguard.Pack) []viewEntry {
	var out []viewEntry
	for i := range p.Language.Views {
		v := &p.Language.Views[i]
		pol := p.Policies[v.Name]
		for _, r := range p.Rules {
			if !r.Action.Decides() {
				continue
			}
			if len(pol.Actions) > 0 && !slices.Contains(pol.Actions, r.Action) {
				continue
			}
			folded := string(normalize.Fold(r.Pattern, p.Language, v, normalize.DefaultOptions()).Runes)
			if r.Match == rule.Contains && pol.MinContains > 0 && len([]rune(folded)) < pol.MinContains {
				continue
			}
			out = append(out, viewEntry{view: v.Name, folded: folded, rule: r})
		}
	}
	return out
}

// TestOneCategoryPerPattern checks that rules entering the same view with
// the same folded pattern share one category, so that a stem never reports
// two categories.
func TestOneCategoryPerPattern(t *testing.T) {
	first := make(map[[2]string]rule.Rule)
	for _, e := range viewEntries(ru.Pack()) {
		k := [2]string{e.view, e.folded}
		if f, ok := first[k]; ok && f.Category != e.rule.Category {
			t.Errorf("view %s: %q (%s) and %q (%s) fold to %q", e.view, f.Pattern, f.Category, e.rule.Pattern, e.rule.Category, e.folded)
			continue
		}
		first[k] = e.rule
	}
}

// TestNoDuplicateFolds checks that no two rules are duplicates: rules with
// the same match mode that fold to the same pattern in every view they are
// active in.
func TestNoDuplicateFolds(t *testing.T) {
	type key struct {
		pattern string
		match   rule.MatchMode
	}
	sig := make(map[key][]string)
	var order []key
	for _, e := range viewEntries(ru.Pack()) {
		k := key{e.rule.Pattern, e.rule.Match}
		if _, ok := sig[k]; !ok {
			order = append(order, k)
		}
		sig[k] = append(sig[k], e.view+":"+e.folded)
	}
	seen := make(map[string]string)
	for _, k := range order {
		s := k.match.String() + " " + strings.Join(sig[k], " ")
		if prev, ok := seen[s]; ok {
			t.Errorf("%q and %q are duplicates: %s", prev, k.pattern, s)
			continue
		}
		seen[s] = k.pattern
	}
}

// TestNoMixedScripts checks that every pattern is written in one script.
func TestNoMixedScripts(t *testing.T) {
	for _, r := range ru.Pack().Rules {
		var cyr, lat bool
		for _, c := range r.Pattern {
			cyr = cyr || unicode.Is(unicode.Cyrillic, c)
			lat = lat || unicode.Is(unicode.Latin, c)
		}
		if cyr && lat {
			t.Errorf("pattern %q mixes Cyrillic and Latin", r.Pattern)
		}
	}
}

// TestAllowRules checks that every allow rule of the pack is needed: with
// the rule removed, its own pattern produces a finding.
func TestAllowRules(t *testing.T) {
	p := ru.Pack()
	for i, r := range p.Rules {
		if r.Action != rule.Allow {
			continue
		}
		q := ru.Pack()
		q.Rules = slices.Delete(q.Rules, i, i+1)
		g := newGuard(t, nickguard.WithPacks(q), nickguard.WithCategories("*"))
		if d := g.Check(r.Pattern); len(d.Findings) == 0 {
			t.Errorf("allow rule %q suppresses nothing", r.Pattern)
		}
	}
}

// TestLatinNicks checks that ordinary Latin nicknames stay clean although
// the cyr view folds them to Cyrillic look-alikes.
func TestLatinNicks(t *testing.T) {
	g := newGuard(t, nickguard.WithPacks(ru.Pack()), nickguard.WithCategories("*"))
	for _, nick := range []string{
		"robert", "error", "runner", "mirror", "harry",
		"nanny", "sunny", "banana", "Vasya", "dragon_slayer", "chess_master",
	} {
		if d := g.Check(nick); d.Action != rule.None {
			t.Errorf("Check(%q) = %s with findings %+v, want NONE", nick, d.Action, d.Findings)
		}
	}
}

// forbiddenStrings returns the strings that no rule may contain, from the
// comma-separated NICKGUARD_FORBIDDEN variable that the leak test of the
// root package reads too; without it the check finds nothing.
func forbiddenStrings() []string {
	var out []string
	for _, s := range strings.Split(os.Getenv("NICKGUARD_FORBIDDEN"), ",") {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
			out = append(out, s)
		}
	}
	return out
}
