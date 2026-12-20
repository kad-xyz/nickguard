package compile

import (
	"strings"
	"testing"
	"unicode"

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

func build(t *testing.T, rules ...rule.Rule) (*Set, []Warning) {
	t.Helper()
	return Build(Config{
		Packs:   []Pack{{Name: "t", Language: testLang}},
		Layers:  [][]rule.Rule{rules},
		Options: normalize.DefaultOptions(),
	})
}

func match(s *Set, nick string) []Match { return s.Match(s.Fold(nick)) }

func TestIsBoundary(t *testing.T) {
	tests := []struct {
		s               string
		inside, outside int
		want            bool
	}{
		{"ab", 0, -1, true}, // start of the nickname
		{"ab", 1, 2, true},  // end of the nickname
		{"a_b", 0, 1, true}, // separator
		{"a b", 2, 1, true}, // space
		{"a1", 0, 1, true},  // letter inside, digit outside
		{"1a", 1, 0, true},  // letter inside, digit outside
		{"a1", 1, 0, true},  // digit inside, letter outside
		{"gD", 1, 0, true},  // left edge: lower before upper
		{"Dg", 1, 0, false}, // left edge: upper before lower
		{"gD", 0, 1, true},  // right edge: lower before upper
		{"Dg", 0, 1, false}, // right edge: upper before lower
		{"rх", 1, 0, true},  // Latin outside, Cyrillic inside
		{"хr", 0, 1, true},  // Cyrillic inside, Latin outside
		{"ab", 1, 0, false}, // same script, same case
		{"АБ", 1, 0, false}, // both upper
		{"12", 1, 0, false}, // both digits
		{"a", 0, 5, true},   // out of range
		{"кЪ", 0, 1, true},  // right edge: lower before upper (Cyrillic)
		{"Кь", 0, 1, false}, // right edge: upper before lower (Cyrillic)
	}
	for _, tt := range tests {
		got := isBoundary([]rune(tt.s), tt.inside, tt.outside)
		if got != tt.want {
			t.Errorf("isBoundary(%q, %d, %d) = %v, want %v", tt.s, tt.inside, tt.outside, got, tt.want)
		}
	}
}

// Review Focus 2: degenerate patterns are dropped with a warning each.
func TestBuildDegeneratePatterns(t *testing.T) {
	rules := []rule.Rule{
		{Pattern: "_", Action: rule.Block, Match: rule.Token, Locale: "t"},
		{Pattern: "ъ", Action: rule.Block, Match: rule.Token, Locale: "t"},
		{Pattern: "a", Action: rule.Block, Match: rule.Contains},
	}
	s, warns := build(t, rules...)
	for _, r := range rules {
		n := 0
		for _, w := range warns {
			if w.Rule.Pattern == r.Pattern {
				n++
			}
		}
		if n != 1 {
			t.Errorf("pattern %q: %d warnings, want 1 (all: %v)", r.Pattern, n, warns)
		}
	}
	for _, v := range s.Views {
		if len(v.Entries) != 0 {
			t.Errorf("view %s: %d entries, want 0", v.Name, len(v.Entries))
		}
	}
	if m := match(s, "банан"); len(m) != 0 {
		t.Fatalf("банан: %d matches, want 0", len(m))
	}
}

func TestBuildSingleRuneTokenKept(t *testing.T) {
	s, warns := build(t, rule.Rule{Pattern: "я", Action: rule.Block, Match: rule.Token, Locale: "t"})
	if len(warns) != 0 {
		t.Fatalf("warnings: %v", warns)
	}
	if m := match(s, "я"); len(m) != 1 {
		t.Fatalf("я: %d matches, want 1", len(m))
	}
}

func TestBuildUnknownLocale(t *testing.T) {
	s, warns := build(t, rule.Rule{Pattern: "word", Action: rule.Block, Match: rule.Token, Locale: "xx"})
	if len(warns) != 1 || !strings.Contains(warns[0].Msg, "not connected") {
		t.Fatalf("warnings: %v", warns)
	}
	if m := match(s, "word"); len(m) != 0 {
		t.Fatalf("word: %d matches, want 0", len(m))
	}
}

func TestBuildLayers(t *testing.T) {
	s, _ := Build(Config{
		Packs: []Pack{{Name: "t", Language: testLang}},
		Layers: [][]rule.Rule{
			{
				{Pattern: "мудак", Action: rule.Block, Match: rule.Token, Locale: "t"},
				{Pattern: "казино", Action: rule.Block, Match: rule.Token, Locale: "t"},
			},
			{
				{Pattern: "мудак", Action: rule.Off, Match: rule.Token, Locale: "t"},
				{Pattern: "казино", Action: rule.Review, Match: rule.Token, Locale: "t"},
				{Pattern: "черновик", Action: rule.Candidate, Match: rule.Token, Locale: "t"},
			},
		},
		Options: normalize.DefaultOptions(),
	})
	if m := match(s, "мудак"); len(m) != 0 {
		t.Errorf("мудак: Off must remove the rule, got %d matches", len(m))
	}
	if m := match(s, "казино"); len(m) != 1 || m[0].Entry.Action != rule.Review {
		t.Errorf("казино: want one Review match, got %+v", m)
	}
	if m := match(s, "черновик"); len(m) != 0 {
		t.Errorf("черновик: Candidate must not match, got %d matches", len(m))
	}
}

func TestBuildResolve(t *testing.T) {
	s, _ := Build(Config{
		Packs: []Pack{{Name: "t", Language: testLang}},
		Layers: [][]rule.Rule{{
			{Pattern: "мудак", Action: rule.Block, Match: rule.Token, Category: "abuse"},
			{Pattern: "казино", Action: rule.Block, Match: rule.Token, Category: "ads"},
		}},
		Options: normalize.DefaultOptions(),
		Resolve: func(r *rule.Rule) (rule.Action, bool) {
			if r.Category == "ads" {
				return rule.None, false
			}
			return rule.Review, true
		},
	})
	if m := match(s, "мудак"); len(m) != 1 || m[0].Entry.Action != rule.Review || m[0].Entry.Rule.Action != rule.Block {
		t.Errorf("мудак: want effective Review with the rule kept as Block, got %+v", m)
	}
	if m := match(s, "казино"); len(m) != 0 {
		t.Errorf("казино: disabled category must not match, got %d", len(m))
	}
}

func TestMatchMergesViews(t *testing.T) {
	s, _ := build(t, rule.Rule{Pattern: "хуй", Action: rule.Block, Match: rule.Contains, Locale: "t"})
	m := match(s, "xX_ХуЙ_Xx")
	if len(m) != 1 {
		t.Fatalf("want one merged match, got %+v", m)
	}
	if m[0].Span != (Span{3, 6}) || s.Views[m[0].View].Name != "cyr" {
		t.Fatalf("got span %v view %s", m[0].Span, s.Views[m[0].View].Name)
	}
}

func TestMatchInvisibleIsNotABoundary(t *testing.T) {
	s, _ := build(t, rule.Rule{Pattern: "мудак", Action: rule.Block, Match: rule.Token, Locale: "t"})
	if m := match(s, "мудак\u200bи"); len(m) != 0 {
		t.Fatalf("an invisible character must not create a boundary, got %+v", m)
	}
}

func TestAllowed(t *testing.T) {
	r := &rule.Rule{}
	e := &Entry{Rule: r}
	found := []Match{
		{Entry: e, Span: Span{2, 4}},
		{Entry: e, Span: Span{5, 9}},
		{Entry: e, Span: Span{0, 1}},
	}
	allows := []Span{{4, 8}, {1, 6}}
	got := allowed(found, allows)
	if len(got) != 2 || got[0].Span != (Span{5, 9}) || got[1].Span != (Span{0, 1}) {
		t.Fatalf("got %+v", got)
	}
}

func TestMatchSplitWords(t *testing.T) {
	rules := []rule.Rule{
		{Pattern: "мудак", Action: rule.Block, Match: rule.Token, Locale: "t"},
		{Pattern: "гад", Action: rule.Block, Match: rule.Prefix, Locale: "t"},
		{Pattern: "жаба", Action: rule.Block, Match: rule.Suffix, Locale: "t"},
	}
	tests := []struct {
		nick string
		want []Span // nil: no match
	}{
		{"му дак", []Span{{0, 6}}},
		{"Вася_му_дак", []Span{{5, 11}}},
		{"му.д.ак", []Span{{0, 7}}},
		{"ому дак", nil},
		{"му дакк", []Span{{0, 7}}},
		{"г_адина", []Span{{0, 4}}},
		{"зеленая_жа_ба", []Span{{8, 13}}},
		{"ж_абаа", []Span{{0, 6}}},
	}
	off, _ := build(t, rules...)
	on, _ := Build(Config{
		Packs:      []Pack{{Name: "t", Language: testLang}},
		Layers:     [][]rule.Rule{rules},
		Options:    normalize.DefaultOptions(),
		SplitWords: true,
	})
	for _, tc := range tests {
		var got []Span
		for _, m := range match(on, tc.nick) {
			got = append(got, m.Span)
		}
		if len(got) != len(tc.want) {
			t.Errorf("split %q: got %v, want %v", tc.nick, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("split %q: got %v, want %v", tc.nick, got, tc.want)
			}
		}
	}
	for _, nick := range []string{"му дак", "Вася_му_дак", "г_адина", "зеленая_жа_ба"} {
		if m := match(off, nick); len(m) != 0 {
			t.Errorf("without split words %q: got %+v, want none", nick, m)
		}
	}
}

// TestMatchSplitWordsAllow checks that an Allow rule is not widened: the
// allowed word "мудак" broken in two does not lift the token "дак".
func TestMatchSplitWordsAllow(t *testing.T) {
	s, _ := Build(Config{
		Packs: []Pack{{Name: "t", Language: testLang}},
		Layers: [][]rule.Rule{{
			{Pattern: "дак", Action: rule.Block, Match: rule.Token, Locale: "t"},
			{Pattern: "мудак", Action: rule.Allow, Match: rule.Token, Locale: "t"},
		}},
		Options:    normalize.DefaultOptions(),
		SplitWords: true,
	})
	m := match(s, "му дак")
	if len(m) != 1 || m[0].Span != (Span{3, 6}) {
		t.Fatalf("got %+v, want the token дак at {3 6}", m)
	}
	if m := match(s, "мудак"); len(m) != 0 {
		t.Fatalf("the allowed word: got %+v, want none", m)
	}
}
