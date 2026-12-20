package form_test

import (
	"strings"
	"sync"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/form"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// input builds an Input the way the guard does: the raw nickname decoded to
// runes, with invalid bytes flagged.
func input(s string) *nickguard.Input {
	return &nickguard.Input{Nick: s, Orig: []rune(s), Invalid: !utf8.ValidString(s)}
}

func span(start, end int) nickguard.Span { return nickguard.Span{Start: start, End: end} }

type formCase struct {
	name  string
	check nickguard.Check
	nick  string
	code  string // empty: no finding expected
	span  nickguard.Span
}

// ruAlphabet is the Russian alphabet in lower case.
const ruAlphabet = "абвгдеёжзийклмнопрстуфхцчшщъыьэюя"

func TestChecks(t *testing.T) {
	latCyr := []*unicode.RangeTable{unicode.Latin, unicode.Cyrillic}
	cases := []formCase{
		// Length
		{"length short", form.Length(3, 20), "ab", form.CodeTooShort, span(0, 2)},
		{"length min ok", form.Length(3, 20), "abc", "", span(0, 0)},
		{"length empty", form.Length(3, 20), "", form.CodeTooShort, span(0, 0)},
		{"length separators count", form.Length(3, 20), "___", "", span(0, 0)},
		{"length separators count inside", form.Length(3, 20), "a_b", "", span(0, 0)},
		{"length max ok", form.Length(3, 20), strings.Repeat("a", 20), "", span(0, 0)},
		{"length long", form.Length(3, 20), strings.Repeat("a", 21), form.CodeTooLong, span(0, 21)},
		{"length runes not bytes", form.Length(3, 6), "привет", "", span(0, 0)},
		{"length runes short", form.Length(7, 20), "привет", form.CodeTooShort, span(0, 6)},
		{"length runes long", form.Length(3, 5), "привет", form.CodeTooLong, span(0, 6)},
		{"length no bounds", form.Length(0, 0), "", "", span(0, 0)},

		// ValidUTF8
		{"utf8 invalid", form.ValidUTF8(), "a\xffb", form.CodeInvalidUTF8, span(1, 2)},
		{"utf8 valid", form.ValidUTF8(), "abc", "", span(0, 0)},
		{"utf8 literal replacement char", form.ValidUTF8(), "a�b", "", span(0, 0)},

		// NoInvisible
		{"invisible zwsp", form.NoInvisible(), "ad\u200bmin", form.CodeInvisibleChars, span(2, 3)},
		{"invisible run", form.NoInvisible(), "a\u200b\u200db", form.CodeInvisibleChars, span(1, 3)},
		{"invisible control", form.NoInvisible(), "a\x01b", form.CodeInvisibleChars, span(1, 2)},
		{"invisible none", form.NoInvisible(), "admin", "", span(0, 0)},
		{"invisible tab is not", form.NoInvisible(), "a\tb", "", span(0, 0)},

		// Scripts
		{"scripts han", form.Scripts(latCyr), "日本語", form.CodeDisallowedScript, span(0, 3)},
		{"scripts han tail", form.Scripts(latCyr), "abc日本", form.CodeDisallowedScript, span(3, 5)},
		{"scripts greek", form.Scripts(latCyr), "αβγ", form.CodeDisallowedScript, span(0, 3)},
		{"scripts lat cyr digits", form.Scripts(latCyr), "Иван_Ivan123", "", span(0, 0)},
		{"scripts symbols ignored", form.Scripts(latCyr), "a!b", "", span(0, 0)},

		// Charset
		{"charset bang", form.Charset("_-."), "user!", form.CodeDisallowedChar, span(4, 5)},
		{"charset space", form.Charset("_-."), "a b", form.CodeDisallowedChar, span(1, 2)},
		{"charset extras ok", form.Charset("_-."), "us_er-1.x", "", span(0, 0)},
		{"charset cyrillic ok", form.Charset("_-."), "привет", "", span(0, 0)},
		{"charset no extras", form.Charset(""), "a_b", form.CodeDisallowedChar, span(1, 2)},

		// NoMixedScripts
		{"mixed cyrillic a", form.NoMixedScripts(form.MixWord), "аdmin", form.CodeMixedScripts, span(0, 5)},
		{"mixed second word", form.NoMixedScripts(form.MixWord), "user_аdmin", form.CodeMixedScripts, span(5, 10)},
		{"mixed with digit", form.NoMixedScripts(form.MixWord), "x1й", form.CodeMixedScripts, span(0, 3)},
		{"mixed words apart", form.NoMixedScripts(form.MixWord), "Иван_Ivan", "", span(0, 0)},
		{"mixed nick scope", form.NoMixedScripts(form.MixNick), "Иван_Ivan", form.CodeMixedScripts, span(0, 9)},
		{"mixed none", form.NoMixedScripts(form.MixNick), "admin_2000", "", span(0, 0)},

		// NoDigitsOnly
		{"digits only", form.NoDigitsOnly(), "12345", form.CodeDigitsOnly, span(0, 5)},
		{"digits with separator", form.NoDigitsOnly(), "123_456", form.CodeDigitsOnly, span(0, 7)},
		{"digits and letters", form.NoDigitsOnly(), "user1", "", span(0, 0)},
		{"digits empty", form.NoDigitsOnly(), "", "", span(0, 0)},
		{"digits separators only", form.NoDigitsOnly(), "___", "", span(0, 0)},

		// Letters
		{"letters ok", form.Letters(ruAlphabet), "Золотой Щит", "", span(0, 0)},
		{"letters upper yo", form.Letters(ruAlphabet), "ЁЖ", "", span(0, 0)},
		{"letters upper alphabet", form.Letters("АБЁ"), "абё", "", span(0, 0)},
		{"letters ukrainian", form.Letters(ruAlphabet), "Її Її", form.CodeDisallowedLetter, span(0, 2)},
		{"letters latin word", form.Letters(ruAlphabet), "Иван Ivan", form.CodeDisallowedLetter, span(5, 9)},
		{"letters digits ignored", form.Letters(ruAlphabet), "Иван2", "", span(0, 0)},
		{"letters empty", form.Letters(ruAlphabet), "", "", span(0, 0)},

		// NoDigits
		{"no digits tail", form.NoDigits(), "Иван2", form.CodeDigits, span(4, 5)},
		{"no digits first run", form.NoDigits(), "a12b34", form.CodeDigits, span(1, 3)},
		{"no digits none", form.NoDigits(), "Иван", "", span(0, 0)},
		{"no digits fullwidth", form.NoDigits(), "２２", form.CodeDigits, span(0, 2)},

		// NoSeparatorEdges
		{"edges leading", form.NoSeparatorEdges(), "_user", form.CodeSeparatorEdges, span(0, 1)},
		{"edges trailing", form.NoSeparatorEdges(), "user_", form.CodeSeparatorEdges, span(4, 5)},
		{"edges leading run", form.NoSeparatorEdges(), "__user", form.CodeSeparatorEdges, span(0, 2)},
		{"edges inside", form.NoSeparatorEdges(), "us_er", "", span(0, 0)},
		{"edges empty", form.NoSeparatorEdges(), "", "", span(0, 0)},

		// MaxSeparatorRun
		{"run double", form.MaxSeparatorRun(1), "a__b", form.CodeSeparatorRun, span(1, 3)},
		{"run mixed separators", form.MaxSeparatorRun(1), "a_-b", form.CodeSeparatorRun, span(1, 3)},
		{"run single", form.MaxSeparatorRun(1), "a_b_c", "", span(0, 0)},
		{"run two allowed", form.MaxSeparatorRun(2), "a__b", "", span(0, 0)},
		{"run three", form.MaxSeparatorRun(2), "a___b", form.CodeSeparatorRun, span(1, 4)},
		{"run trailing", form.MaxSeparatorRun(1), "ab__", form.CodeSeparatorRun, span(2, 4)},

		// NoURL
		{"url www", form.NoURL(), "www.site.com", form.CodeURLLike, span(0, 12)},
		{"url telegram", form.NoURL(), "t.me/x", form.CodeURLLike, span(0, 6)},
		{"url http", form.NoURL(), "http://a", form.CodeURLLike, span(0, 8)},
		{"url domain", form.NoURL(), "site.ru", form.CodeURLLike, span(0, 7)},
		{"url https", form.NoURL(), "https://x", form.CodeURLLike, span(0, 9)},
		{"url upper case", form.NoURL(), "WWW.Site.COM", form.CodeURLLike, span(0, 12)},
		{"url path", form.NoURL(), "site.com/page", form.CodeURLLike, span(0, 13)},
		{"url name with dot", form.NoURL(), "mr.smith", "", span(0, 0)},
		{"url zone as prefix", form.NoURL(), "my.company", "", span(0, 0)},
		{"url word http", form.NoURL(), "httpster", "", span(0, 0)},
		{"url plain", form.NoURL(), "user", "", span(0, 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.check.Check(input(tc.nick))
			if tc.code == "" {
				if len(got) != 0 {
					t.Fatalf("Check(%q) = %+v, want no findings", tc.nick, got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("Check(%q) = %+v, want one finding %s", tc.nick, got, tc.code)
			}
			f := got[0]
			if f.Code != tc.code || f.Span != tc.span {
				t.Errorf("Check(%q) = %s %+v, want %s %+v", tc.nick, f.Code, f.Span, tc.code, tc.span)
			}
			if f.Action != rule.Block {
				t.Errorf("Check(%q) action = %v, want BLOCK", tc.nick, f.Action)
			}
			if f.Rule != nil || f.View != "" {
				t.Errorf("Check(%q) = %+v, want no rule and no view", tc.nick, f)
			}
		})
	}
}

func TestWithAction(t *testing.T) {
	got := form.Length(3, 20, form.WithAction(rule.Review)).Check(input("ab"))
	if len(got) != 1 || got[0].Action != rule.Review {
		t.Fatalf("Length with Review on %q = %+v, want one REVIEW finding", "ab", got)
	}
	got = form.NoURL(nil, form.WithAction(rule.Reserved)).Check(input("site.ru"))
	if len(got) != 1 || got[0].Action != rule.Reserved {
		t.Fatalf("NoURL with Reserved on %q = %+v, want one RESERVED finding", "site.ru", got)
	}
	got = form.Letters(ruAlphabet, form.WithAction(rule.Review)).Check(input("Ivan"))
	if len(got) != 1 || got[0].Action != rule.Review {
		t.Fatalf("Letters with Review on %q = %+v, want one REVIEW finding", "Ivan", got)
	}
	got = form.NoDigits(form.WithAction(rule.Review)).Check(input("Иван2"))
	if len(got) != 1 || got[0].Action != rule.Review {
		t.Fatalf("NoDigits with Review on %q = %+v, want one REVIEW finding", "Иван2", got)
	}
}

func TestDefaultClean(t *testing.T) {
	for _, nick := range []string{"Иван_Ivan", "mr.smith", "user-2000", "привет"} {
		for _, c := range form.Default() {
			if got := c.Check(input(nick)); len(got) != 0 {
				t.Errorf("Default on %q: %+v, want none", nick, got)
			}
		}
	}
}

func allChecks() []nickguard.Check {
	return append(form.Default(),
		form.Scripts(nil),
		form.Charset(""),
		form.NoMixedScripts(form.MixNick),
		form.MaxSeparatorRun(-1),
		form.Length(-1, -1),
		form.Letters(ruAlphabet),
		form.Letters(""),
		form.NoDigits(),
	)
}

func TestNoPanic(t *testing.T) {
	nicks := []string{
		"",
		"\xff\xfe\xfd",
		"\u200b\u200b",
		"___",
		strings.Repeat("ab_", 33334),
		strings.Repeat("日", 100000),
		strings.Repeat("_", 100000),
		strings.Repeat("aа", 50000),
	}
	for _, c := range allChecks() {
		if got := c.Check(nil); got != nil {
			t.Errorf("Check(nil) = %+v, want nil", got)
		}
		if got := c.Check(&nickguard.Input{}); len(got) > 2 {
			t.Errorf("Check(empty input) = %+v", got)
		}
		for _, nick := range nicks {
			for _, f := range c.Check(input(nick)) {
				n := utf8.RuneCountInString(nick)
				if f.Span.Start < 0 || f.Span.Start > f.Span.End || f.Span.End > n {
					t.Errorf("%s on %d runes: bad span %+v", f.Code, n, f.Span)
				}
			}
		}
	}
}

func TestConcurrent(t *testing.T) {
	checks := allChecks()
	nicks := []string{"аdmin", "a__b", "www.site.com", "12345", "ad\u200bmin", "a\xffb", "Иван_Ivan"}
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				for _, c := range checks {
					c.Check(input(nicks[i%len(nicks)]))
				}
			}
		}()
	}
	wg.Wait()
}

// stubPack is a minimal pack: a cyr view mapping Latin look-alikes to
// Cyrillic and one CONTAINS BLOCK rule.
func stubPack() nickguard.Pack {
	lang := &normalize.Language{
		Code:     "t",
		Alphabet: func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) },
		Fold:     map[rune]rune{'ё': 'е'},
		Views: []normalize.View{
			{Name: "cyr", Map: map[rune]string{'x': "х", 'y': "у"}},
		},
	}
	return nickguard.Pack{
		Name:     "t",
		Language: lang,
		Rules: []rule.Rule{
			{Pattern: "хуй", Category: "profanity", Action: rule.Block, Match: rule.Contains, Severity: 3},
		},
	}
}

func TestGuardWithForm(t *testing.T) {
	g, err := nickguard.New(nickguard.WithPacks(stubPack()), nickguard.WithChecks(form.Default()...))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	d := g.Check("xyй")
	if d.Action != rule.Block {
		t.Fatalf("Check(%q).Action = %v, want BLOCK", "xyй", d.Action)
	}
	var match, mixed bool
	for _, f := range d.Findings {
		switch f.Code {
		case "rule.match":
			match = true
		case form.CodeMixedScripts:
			mixed = true
		}
	}
	if !match || !mixed {
		t.Fatalf("Check(%q).Findings = %+v, want rule.match and form.mixed_scripts", "xyй", d.Findings)
	}
	if d.Findings[0].Code != "rule.match" {
		t.Errorf("first finding = %s, want rule.match", d.Findings[0].Code)
	}
}

func TestGuardEmptyAndSeparators(t *testing.T) {
	g, err := nickguard.New(nickguard.WithChecks(form.Default()...))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	cases := []struct {
		nick  string
		first string
		has   []string
		not   string
	}{
		{"", form.CodeTooShort, nil, ""},
		{"___", form.CodeSeparatorEdges, []string{form.CodeSeparatorRun}, form.CodeTooShort},
	}
	for _, tc := range cases {
		d := g.Check(tc.nick)
		if d.Action != rule.Block {
			t.Errorf("Check(%q).Action = %v, want BLOCK", tc.nick, d.Action)
		}
		if len(d.Findings) == 0 || d.Findings[0].Code != tc.first {
			t.Errorf("Check(%q).Findings = %+v, want %s first", tc.nick, d.Findings, tc.first)
			continue
		}
		codes := map[string]bool{}
		for _, f := range d.Findings {
			codes[f.Code] = true
		}
		for _, c := range tc.has {
			if !codes[c] {
				t.Errorf("Check(%q).Findings = %+v, want %s", tc.nick, d.Findings, c)
			}
		}
		if tc.not != "" && codes[tc.not] {
			t.Errorf("Check(%q).Findings = %+v, want no %s", tc.nick, d.Findings, tc.not)
		}
	}
}
