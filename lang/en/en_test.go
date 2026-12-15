package en_test

import (
	"os"
	"strings"
	"testing"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/rule"
)

// newGuard builds a guard over the English pack with every category on.
func newGuard(t *testing.T, p nickguard.Pack) *nickguard.Guard {
	t.Helper()
	g, err := nickguard.New(nickguard.WithPacks(p), nickguard.WithCategories("*"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return g
}

// hasRule reports whether d has a finding produced by r.
func hasRule(d nickguard.Decision, r rule.Rule) bool {
	for _, f := range d.Findings {
		if f.Rule != nil && f.Rule.Key() == r.Key() && f.Rule.Action == r.Action {
			return true
		}
	}
	return false
}

func TestEmbeddedData(t *testing.T) {
	if err := en.Err(); err != nil {
		t.Fatalf("Err() = %v", err)
	}
}

func TestRules(t *testing.T) {
	p := en.Pack()
	if p.Name != "en" {
		t.Errorf("Name = %q, want en", p.Name)
	}
	if len(p.Rules) <= 500 {
		t.Errorf("got %d rules, want more than 500", len(p.Rules))
	}
	described := make(map[string]bool)
	for _, c := range p.Categories {
		if c.Name == "" || c.Group == "" || c.Description == "" {
			t.Errorf("incomplete category %+v", c)
		}
		if c.DefaultOff {
			t.Errorf("category %s is off by default", c.Name)
		}
		described[c.Name] = true
	}
	forbidden := forbiddenStrings()
	seen := make(map[rule.Key]bool)
	for _, r := range p.Rules {
		if r.Source == "" || r.Category == "" {
			t.Errorf("rule %q: empty source or category", r.Pattern)
		}
		if r.SourceURL == "" {
			t.Errorf("rule %q: empty source_url", r.Pattern)
		}
		if r.Locale != "en" {
			t.Errorf("rule %q: locale %q, want en", r.Pattern, r.Locale)
		}
		if !described[r.Category] {
			t.Errorf("rule %q: category %q is not in categories.csv", r.Pattern, r.Category)
		}
		if seen[r.Key()] {
			t.Errorf("rule %q %s: duplicate key", r.Pattern, r.Match)
		}
		seen[r.Key()] = true
		for _, s := range forbidden {
			if strings.Contains(strings.ToLower(r.Pattern), s) {
				t.Errorf("rule %q contains a forbidden substring", r.Pattern)
			}
		}
	}
}

// TestSelfCheck makes sure every deciding rule finds its own pattern, unless
// an ALLOW rule takes the finding away.
func TestSelfCheck(t *testing.T) {
	p := en.Pack()
	g := newGuard(t, p)

	bare := en.Pack(en.WithoutRules())
	for _, r := range p.Rules {
		if r.Action != rule.Allow {
			bare.Rules = append(bare.Rules, r)
		}
	}
	gBare := newGuard(t, bare)

	for _, r := range p.Rules {
		if !r.Action.Decides() {
			continue
		}
		if hasRule(g.Check(r.Pattern), r) {
			continue
		}
		if hasRule(gBare.Check(r.Pattern), r) {
			continue // taken away by the allow list
		}
		t.Errorf("rule %q %s %s does not match its own pattern", r.Pattern, r.Match, r.Action)
	}
}

func TestNicks(t *testing.T) {
	g := newGuard(t, en.Pack())
	tests := []struct {
		nick string
		want rule.Action
	}{
		{"fuck", rule.Block},
		{"FUCK", rule.Block},
		{"f.u.c.k", rule.Block},
		{"f u c k", rule.Block},
		{"f_u_c_k", rule.Block},
		{"a_ss", rule.Block},
		{"fuuuuck", rule.Block},
		{"fuсk", rule.Block}, // Cyrillic es
		{"аss", rule.Block},  // Cyrillic a
		{"sh1t", rule.Block},
		{"b!tch", rule.Block},
		{"f*ck", rule.Block}, // masked letter
		{"sh*t", rule.Block},
		{"S\u0397IT", rule.Block},   // Greek capital eta
		{"\u039CILF", rule.Block},   // Greek capital mu
		{"\u039DIGGER", rule.Block}, // Greek capital nu
		{"PUSS\u03A5", rule.Block},  // Greek capital upsilon
		{"\u04C0DIOT", rule.Review}, // Cyrillic palochka
		{"dick", rule.Review},       // ordinary word override
		{"cock", rule.Block},

		{"class", rule.None},
		{"assassin", rule.None},
		{"Scunthorpe", rule.None},
		{"cocktail", rule.None},
		{"passport", rule.None},
		{"bass", rule.None},
		{"grape", rule.None},
		{"analyst", rule.None},

		// An allow-listed word with a case change inside counts only as a
		// word of its own.
		{"TomAss", rule.Block},
		{"BobAss", rule.Block},
		{"TommAss", rule.Block},
		{"PeaCockk", rule.None},
		{"CumBerr", rule.None},
		{"MagnaCumLaudee", rule.None},
		{"MagnaCumLaude", rule.None},
		{"PeaCock", rule.None},
		{"ClassAct", rule.None},
		{"TomMass", rule.None},
		{"AssAssin", rule.None},
		{"Assassin", rule.None},
	}
	for _, tt := range tests {
		d := g.Check(tt.nick)
		if d.Action != tt.want {
			t.Errorf("Check(%q).Action = %s, want %s (findings %+v)", tt.nick, d.Action, tt.want, d.Findings)
		}
	}
}

func TestLatView(t *testing.T) {
	lang := en.Language()
	if lang.Code != "en" {
		t.Errorf("Code = %q, want en", lang.Code)
	}
	if len(lang.Views) != 1 || lang.Views[0].Name != "lat" {
		t.Fatalf("Views = %+v, want one view lat", lang.Views)
	}
	m := lang.Views[0].Map
	for from, to := range map[rune]string{
		'4': "a", '@': "a", '3': "e", '1': "i", '!': "i", '0': "o",
		'5': "s", '$': "s", '7': "t", '+': "t", '8': "b",
		'а': "a", 'с': "c", 'о': "o", 'е': "e", 'р': "p", 'х': "x",
		'α': "a", 'ο': "o",
		'η': "h", 'μ': "m", 'ν': "n", 'υ': "y", 'ӏ': "i",
		'ⓐ': "a", 'ⓩ': "z",
	} {
		if got, ok := m[from]; !ok || got != to {
			t.Errorf("Map[%q] = %q, %v; want %q", from, got, ok, to)
		}
	}
	for _, r := range []rune{'v', 'б', 'г'} {
		if got, ok := m[r]; ok {
			t.Errorf("Map[%q] = %q, want no entry", r, got)
		}
	}
	for r := range m {
		if r >= 'a' && r <= 'z' {
			t.Errorf("Map has an entry for the Latin letter %q", r)
		}
	}
}

func TestWithoutRules(t *testing.T) {
	p := en.Pack(en.WithoutRules())
	if len(p.Rules) != 0 {
		t.Errorf("got %d rules, want none", len(p.Rules))
	}
	if p.Language == nil || len(p.Language.Views) == 0 {
		t.Error("language is missing")
	}
	if len(p.Categories) == 0 {
		t.Error("categories are missing")
	}
}

func TestPackReturnsCopies(t *testing.T) {
	p := en.Pack()
	p.Rules[0].Pattern = "changed"
	p.Categories[0].Name = "changed"
	p.Language.Views[0].Map['q'] = "changed"
	p.Language.Views[0].Name = "changed"

	lang := en.Language()
	lang.Views[0].Map['w'] = "changed"

	q := en.Pack()
	if q.Rules[0].Pattern == "changed" {
		t.Error("rules are shared between calls")
	}
	if q.Categories[0].Name == "changed" {
		t.Error("categories are shared between calls")
	}
	if _, ok := q.Language.Views[0].Map['q']; ok {
		t.Error("view map is shared between Pack calls")
	}
	if _, ok := q.Language.Views[0].Map['w']; ok {
		t.Error("view map is shared between Language and Pack")
	}
	if q.Language.Views[0].Name != "lat" {
		t.Error("views are shared between calls")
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

// The English pack reserves service and staff names on its own, as whole
// nicknames only, also when written with lookalikes.
func TestReservedNames(t *testing.T) {
	g, err := nickguard.New(nickguard.WithPacks(en.Pack()))
	if err != nil {
		t.Fatal(err)
	}
	for _, nick := range []string{
		"ADMlN", "adm1n", "Supp0rt", "MODERATOR", "admin", "official", "staff",
		"root", "system", "s.u.p.p.o.r.t", "b0t", "helpdesk", "Developer",
	} {
		if d := g.Check(nick); d.Action != rule.Reserved {
			t.Errorf("Check(%q) = %s, want RESERVED; findings %+v", nick, d.Action, d.Findings)
		}
	}
	for _, nick := range []string{"Admin2024", "administrator_fan", "support_team", "rooted", "botanist", "mood", "Mood", "mod", "dev", "Dev", "deev", "Deev"} {
		if d := g.Check(nick); d.Action == rule.Reserved {
			t.Errorf("Check(%q) = RESERVED, want no reserved finding: names are reserved as whole nicknames, and mod and dev are not reserved (they would reserve mood and Deev)", nick)
		}
	}
}
