package nickguard

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

var skeletonUpdateGolden = flag.Bool("skeleton.update", false, "rewrite testdata/skeleton_v1.golden")

// skeletonGoldenPath is the golden file that pins every SkeletonV1 key.
var skeletonGoldenPath = filepath.Join("testdata", "skeleton_v1.golden")

// skeletonV1TableSHA256 is the SHA-256 of every frozen table of
// SkeletonV1, see skeletonTableDigest. It must never change.
const skeletonV1TableSHA256 = "28456ca10f8b247095fded165d10fb0c97bc0c15cab4709e5a73cfff4f2fb7db"

func TestSkeletonV1SameKey(t *testing.T) {
	groups := [][]string{
		{
			"admin",
			"\u0430dmin", // Cyrillic а
			"Admin",
			"adm1n",
			"a_d_m_i_n",
			"ADMIN",
			"ａｄｍｉｎ", // fullwidth
			"admln",
		},
		{"player1", "playerl", "playeri"},
		{"сосо", "coco"}, // Cyrillic сосо
	}
	for _, g := range groups {
		want := SkeletonV1(g[0])
		for _, nick := range g[1:] {
			if got := SkeletonV1(nick); got != want {
				t.Errorf("SkeletonV1(%q) = %q, want %q (the key of %q)", nick, got, want, g[0])
			}
		}
	}
}

func TestSkeletonV1DifferentKeys(t *testing.T) {
	pairs := [][2]string{
		{"player3", "playere"},
		{"anna", "ana"},
		{"Вася", "Vasya"},
	}
	for _, p := range pairs {
		a, b := SkeletonV1(p[0]), SkeletonV1(p[1])
		if a == b {
			t.Errorf("SkeletonV1(%q) == SkeletonV1(%q) == %q, want different keys", p[0], p[1], a)
		}
	}
}

func TestSkeletonV1Values(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"admin", "admin"},
		{"adm1n", "admin"},
		{"0o0", "ooo"},
		{"player|", "piayeri"},
		{"player3", "piayer3"},
		{"сосо", "coco"},
		{"ёжик", "e\u0436\u0438k"},
		{"йод", "\u0438o\u0434"},
		{"ad\u200Bmin", "admin"},
		{"a\u0336d\u0336m\u0336i\u0336n\u0336", "admin"},
		{"___", ""},
	}
	for _, tt := range tests {
		if got := SkeletonV1(tt.in); got != tt.want {
			t.Errorf("SkeletonV1(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestSkeletonV1InvalidUTF8(t *testing.T) {
	for _, in := range []string{"\xff", "a\xffb", "ad\xffmin", "\xed\xa0\x80", "\xc3", "\xc3\x28", "\xf4\x90\x80\x80"} {
		got := SkeletonV1(in)
		if !utf8.ValidString(got) {
			t.Errorf("SkeletonV1(%q) = %q, not valid UTF-8", in, got)
		}
	}
	if got := SkeletonV1("ad\xffmin"); got != "admin" {
		t.Errorf("SkeletonV1(%q) = %q, want %q", "ad\xffmin", got, "admin")
	}
}

func TestSkeletonV1Idempotent(t *testing.T) {
	for _, nick := range skeletonGoldenInputs() {
		k := SkeletonV1(nick)
		if kk := SkeletonV1(k); kk != k {
			t.Errorf("SkeletonV1(SkeletonV1(%q)) = %q, want %q", nick, kk, k)
		}
	}
}

func TestSkeletonV1Golden(t *testing.T) {
	inputs := skeletonGoldenInputs()
	if *skeletonUpdateGolden {
		if err := os.MkdirAll(filepath.Dir(skeletonGoldenPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(skeletonGoldenPath, []byte(skeletonGoldenRender(inputs)), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s with %d lines", skeletonGoldenPath, len(inputs))
		return
	}

	data, err := os.ReadFile(skeletonGoldenPath)
	if err != nil {
		t.Fatalf("read golden file: %v (regenerate with -skeleton.update only for a new table)", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) < 200 {
		t.Fatalf("golden file has %d lines, want at least 200", len(lines))
	}

	// Every golden line must still hold: this is the guard against any
	// change of the key, including Unicode data upgrades.
	nicks := make([]string, 0, len(lines))
	for i, line := range lines {
		nick, key, ok := skeletonParseGoldenLine(line)
		if !ok {
			t.Errorf("line %d: malformed %q", i+1, line)
			continue
		}
		nicks = append(nicks, nick)
		if got := SkeletonV1(nick); got != key {
			t.Errorf("line %d: SkeletonV1(%q) = %q, golden %q", i+1, nick, got, key)
		}
	}

	// The input list and the golden file must not drift apart.
	if !slices.Equal(nicks, inputs) {
		t.Errorf("golden nicknames differ from skeletonGoldenInputs (%d vs %d entries)", len(nicks), len(inputs))
	}
}

func TestSkeletonV1TableHash(t *testing.T) {
	if got := skeletonTableDigest(); got != skeletonV1TableSHA256 {
		t.Fatalf("SkeletonV1 table SHA-256 = %s, want %s: the table is frozen, add SkeletonV2 instead", got, skeletonV1TableSHA256)
	}
}

func TestSkeletonV1UnicodeVersion(t *testing.T) {
	var got [3]int
	for i, p := range strings.SplitN(unicode.Version, ".", 3) {
		n, err := strconv.Atoi(p)
		if err != nil {
			t.Fatalf("unicode.Version = %q: %v", unicode.Version, err)
		}
		got[i] = n
	}
	if got[0] < 15 {
		t.Fatalf("unicode.Version = %q, want 15.0.0 or later: SkeletonV1 is frozen at Unicode 15.0.0", unicode.Version)
	}
}

func TestSkeletonV1DropsLaterCodePoints(t *testing.T) {
	// U+1C89, a Cyrillic capital letter, was assigned in Unicode 16.0.
	const newRune = '\u1C89'
	if skeletonV1IsKnown(newRune) {
		t.Fatalf("%U is in the Unicode 15.0.0 snapshot", newRune)
	}
	if !skeletonV1IsKnown('A') || !skeletonV1IsKnown('\u0416') {
		t.Fatal("the Unicode 15.0.0 snapshot misses assigned letters")
	}
	for _, in := range []string{"ad\u1C89min", "\u1C89admin\u1C8A"} {
		if got := SkeletonV1(in); got != "admin" {
			t.Errorf("SkeletonV1(%q) = %q, want %q", in, got, "admin")
		}
	}
}

func TestSkeletonV1CaseInsensitive(t *testing.T) {
	bad := 0
	report := func(format string, args ...any) {
		bad++
		if bad <= 50 {
			t.Errorf(format, args...)
		}
	}
	for _, rr := range skeletonV1Known.R16 {
		for r := rune(rr.Lo); r <= rune(rr.Hi); r += rune(rr.Stride) {
			skeletonCheckCase(r, report)
		}
	}
	for _, rr := range skeletonV1Known.R32 {
		for r := rune(rr.Lo); r <= rune(rr.Hi); r += rune(rr.Stride) {
			skeletonCheckCase(r, report)
		}
	}
	if bad > 50 {
		t.Errorf("... %d case violations in all", bad)
	}

	words := []string{"\u03A3\u039F\u03A3", "\u03C3\u03BF\u03C2", "\u03A3\u03BF\u03C2"}
	want := SkeletonV1(words[0])
	for _, w := range words[1:] {
		if got := SkeletonV1(w); got != want {
			t.Errorf("SkeletonV1(%q) = %q, want %q (the key of %q)", w, got, want, words[0])
		}
	}

	for _, nick := range skeletonGoldenInputs() {
		k := SkeletonV1(nick)
		if u := SkeletonV1(strings.ToUpper(nick)); u != k {
			t.Errorf("SkeletonV1(ToUpper(%q)) = %q, want %q", nick, u, k)
		}
		if l := SkeletonV1(strings.ToLower(nick)); l != k {
			t.Errorf("SkeletonV1(ToLower(%q)) = %q, want %q", nick, l, k)
		}
	}
}

// skeletonCheckCase reports a code point whose simple case forms, as far
// as they are known to Unicode 15.0.0, give different keys.
func skeletonCheckCase(r rune, report func(string, ...any)) {
	k := SkeletonV1(string(r))
	for _, c := range []rune{unicode.ToUpper(r), unicode.ToLower(r), unicode.ToTitle(r)} {
		if c == r || !skeletonV1IsKnown(c) {
			continue
		}
		if kc := SkeletonV1(string(c)); kc != k {
			report("SkeletonV1(%q %U) = %q, but its case form %q %U gives %q", r, r, k, c, c, kc)
		}
	}
}

// TestSkeletonV1ASCIIPath checks that the ASCII shortcut gives the same
// key as the full pipeline.
func TestSkeletonV1ASCIIPath(t *testing.T) {
	var inputs []string
	for c := 0; c < utf8.RuneSelf; c++ {
		inputs = append(inputs, string(rune(c)), "a"+string(rune(c))+"b")
	}
	for _, nick := range skeletonGoldenInputs() {
		if skeletonV1IsASCII(nick) {
			inputs = append(inputs, nick)
		}
	}
	for _, in := range inputs {
		if got, want := skeletonV1ASCII(in), skeletonV1Full(in); got != want {
			t.Errorf("skeletonV1ASCII(%q) = %q, full pipeline %q", in, got, want)
		}
	}
}

func TestSkeletonV1TableShape(t *testing.T) {
	for from, to := range skeletonV1Table {
		if s := string(from); skeletonV1Prepare(s) != s {
			t.Errorf("key %U is unreachable: earlier steps turn it into %q", from, skeletonV1Prepare(s))
		}
		if to < 'a' || to > 'z' {
			t.Errorf("value of %U is %U, want a lower-case ASCII letter", from, to)
		}
		if _, ok := skeletonV1Table[to]; ok {
			t.Errorf("value of %U is %U, which is a key itself", from, to)
		}
	}
	for _, r := range "0123456789" {
		if r == '0' || r == '1' {
			continue
		}
		if _, ok := skeletonV1Table[r]; ok {
			t.Errorf("digit %q is folded; only 0 and 1 may be", r)
		}
	}
}

func TestSkeletonReservedMatching(t *testing.T) {
	g, err := New(WithPacks(Pack{
		Name:     "t",
		Language: &normalize.Language{Code: "t", Views: []normalize.View{{Name: "lat"}}},
		Rules: []rule.Rule{{
			Pattern:  "admin",
			Category: "impersonation",
			Action:   rule.Reserved,
			Match:    rule.Exact,
		}},
	}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	for _, nick := range []string{"Admin", "adm1n", "\u0430dmin", "a.d.m.i.n"} {
		d := g.Check(nick)
		if d.Action != rule.Reserved {
			t.Errorf("Check(%q).Action = %v, want %v", nick, d.Action, rule.Reserved)
			continue
		}
		if len(d.Findings) != 1 {
			t.Errorf("Check(%q) has %d findings, want 1: %+v", nick, len(d.Findings), d.Findings)
			continue
		}
		f := d.Findings[0]
		if f.Rule == nil || f.Rule.Pattern != "admin" {
			t.Errorf("Check(%q) finding rule = %+v, want pattern %q", nick, f.Rule, "admin")
		}
		if f.Action != rule.Reserved {
			t.Errorf("Check(%q) finding action = %v, want %v", nick, f.Action, rule.Reserved)
		}
		// The Cyrillic "а" is found only by the lookalike key.
		if nick == "\u0430dmin" && f.View != "skeleton" {
			t.Errorf("Check(%q) finding view = %q, want %q", nick, f.View, "skeleton")
		}
	}

	if d := g.Check("administrator"); d.Action != rule.None || len(d.Findings) != 0 {
		t.Errorf("Check(%q) = %v with %d findings, want None without findings", "administrator", d.Action, len(d.Findings))
	}
}

// skeletonSource is a rule source with fixed rules.
type skeletonSource struct{ rules []rule.Rule }

func (s skeletonSource) Name() string { return "skeleton-test" }

func (s skeletonSource) Load(context.Context) ([]rule.Rule, error) {
	return s.rules, nil
}

func TestSkeletonReservedFromReload(t *testing.T) {
	src := skeletonSource{rules: []rule.Rule{{
		Pattern:  "admin",
		Category: "impersonation",
		Action:   rule.Reserved,
		Match:    rule.Exact,
	}}}
	g, err := New(
		WithPacks(Pack{
			Name:     "t",
			Language: &normalize.Language{Code: "t", Views: []normalize.View{{Name: "lat"}}},
		}),
		WithSources(src),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := g.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	d := g.Check("\u0430dm1n") // Cyrillic а and digit 1: found only by key
	if d.Action != rule.Reserved || len(d.Findings) != 1 {
		t.Fatalf("Check after Reload = %v with %+v, want Reserved with one finding", d.Action, d.Findings)
	}
	if f := d.Findings[0]; f.View != "skeleton" || f.Rule == nil || f.Rule.Pattern != "admin" {
		t.Errorf("finding = %+v, want a lookalike match of admin", f)
	}
}

// skeletonTableDigest hashes every frozen table: the lookalike table sorted
// by key, one "U+XXXX\tU+YYYY\n" line per entry, then each range table
// under a "# name" line, one "U+LO..U+HI/stride" line per range.
func skeletonTableDigest() string {
	keys := make([]rune, 0, len(skeletonV1Table))
	for k := range skeletonV1Table {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	h := sha256.New()
	for _, k := range keys {
		_, _ = fmt.Fprintf(h, "%U\t%U\n", k, skeletonV1Table[k])
	}
	tables := []struct {
		name string
		tab  *unicode.RangeTable
	}{
		{"control", skeletonV1Control},
		{"invisible", skeletonV1InvisibleExtra},
		{"known", skeletonV1Known},
		{"word", skeletonV1Word},
		{"nonspacing", skeletonV1Nonspacing},
		{"format", skeletonV1Format},
	}
	for _, t := range tables {
		_, _ = fmt.Fprintf(h, "# %s\n", t.name)
		for _, r := range t.tab.R16 {
			_, _ = fmt.Fprintf(h, "%U..%U/%d\n", rune(r.Lo), rune(r.Hi), r.Stride)
		}
		for _, r := range t.tab.R32 {
			_, _ = fmt.Fprintf(h, "%U..%U/%d\n", rune(r.Lo), rune(r.Hi), r.Stride)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// skeletonGoldenRender formats one "nick<TAB>key" line per nickname. Both
// columns are Go-quoted so that invisible characters and invalid bytes stay
// visible and the file round-trips exactly.
func skeletonGoldenRender(nicks []string) string {
	var b strings.Builder
	for _, n := range nicks {
		b.WriteString(strconv.Quote(n))
		b.WriteByte('\t')
		b.WriteString(strconv.Quote(SkeletonV1(n)))
		b.WriteByte('\n')
	}
	return b.String()
}

// skeletonParseGoldenLine splits and unquotes a golden line.
func skeletonParseGoldenLine(line string) (nick, key string, ok bool) {
	a, b, found := strings.Cut(line, "\t")
	if !found {
		return "", "", false
	}
	nick, err := strconv.Unquote(a)
	if err != nil {
		return "", "", false
	}
	key, err = strconv.Unquote(b)
	if err != nil {
		return "", "", false
	}
	return nick, key, true
}

// skeletonGoldenInputs lists the nicknames pinned by the golden file: a
// fixed list followed by every key of the lookalike table on its own.
func skeletonGoldenInputs() []string {
	nicks := []string{
		// Empty and separator-only input.
		"", "___", "   ", "\t", "\n", ".", "-", "._-_.", "!!!", "@#$%",

		// One key for all forms of "admin".
		"admin", "Admin", "ADMIN", "aDmIn",
		"\u0430dmin", // Cyrillic а
		"аԁміп",      // Cyrillic а ԁ м і п
		"adm1n", "admln", "adm|n", "admIn", "4dmin",
		"a_d_m_i_n", "a.d.m.i.n", "a d m i n", "a-d-m-i-n", "Ad-Min_2000",
		"ａｄｍｉｎ", // fullwidth
		"ＡＤＭＩＮ", // fullwidth capitals
		"ⓐⓓⓜⓘⓝ", // circled
		"⒜⒟⒨⒤⒩", // parenthesized
		"\U0001F130\U0001F133\U0001F13C\U0001F138\U0001F13D", // squared
		"\U0001F150\U0001F153\U0001F15C\U0001F158\U0001F15D", // negative circled
		"\U0001F170\U0001F173\U0001F17C\U0001F178\U0001F17D", // negative squared
		"\U0001D41A\U0001D41D\U0001D426\U0001D422\U0001D427", // mathematical bold
		"ᴀᴅᴍɪɴ",      // small capitals
		"\u0251dmin", // Latin alpha
		"\u03B1dmin", // Greek alpha
		"àdmîn", "ádmín", "ädmïn",
		"ad\u200Bmin", "ad\u00ADmin", "ad\u2060min", "ad\uFE0Fmin", "\u3164admin",
		"\u202Enimda", "admin\U000E0041", "a\x00dmin", "ad\xffmin",
		"a\u0336d\u0336m\u0336i\u0336n\u0336",
		"admin\u0301", "|admin|", "｜admin", "¦admin", "∣admin", "│admin",
		"administrator", "superadmin", "admins",

		// The class {1, l, i, |} and 0/o.
		"player1", "playerl", "playeri", "playerI", "playerL", "player|", "player\u0131",
		"player0", "playero", "playerO", "player\u043E", "player\u03BF",
		"lol", "1o1", "LOL", "l0l", "ʟᴏʟ",
		"o0o0", "OOO", "000", "111", "lll", "iii", "|||", "ǀǀǀ", "Il1|",
		"l33t", "1337", "leet", "0xDEADBEEF",

		// No replacements by meaning.
		"player3", "playere", "player4", "playera", "player5", "players",
		"player7", "playert", "player8", "playerb", "player9", "playerg",
		"2023", "42", "x2", "x\u00B2", "①②③", "½", "Ⅻ",

		// Repeats are kept.
		"anna", "ana", "annna", "aaa", "aa", "a",

		// Cyrillic.
		"Вася", "Vasya", "вася", "ВАСЯ", "Vasia",
		"сосо", "coco", "СОСО", "Сосо",
		"ёжик", "ежик", "йод", "иод", "Їжак", "жук", "щука", "яблоко",
		"Привет", "привет", "мир", "Мир", "МИР",
		"Ромашка", "ромашка", "Наталья", "наталья",
		"ТОР", "top", "тор", "кот", "kot", "KOT", "Кот",
		"Москва", "Moskva", "МОСКВА",
		"Ѕорһіе", "s0ph1e", "sophie", "Sophie",
		"ԁоɡ", "dog",
		"\u051Bu\u0435u\u0435", "queue",
		"\u051D\u0435b", "web",
		"Ӏгорь", "ӏгорь", "Игорь",

		// Greek.
		"ΑΘΗΝΑ", "αθηνα", "Αλφα", "alpha",
		"νικη", "nike", "ρορ", "pop", "ΧΑΟΣ",
		"\u0397ello", "Hello", "\u03A4est", "test",
		"\u039D\u0399\u039A\u0395", "NIKE", "\u03A5\u0395\u03A3", "YES", "\u03C5\u03B5s", "yes",
		"\u03BC\u03BFm", "mom", "\u03BD\u03BFte", "vote",
		"\u03B3es", "yes", "\u03B7o", "no", "\u03C5p", "up",
		"\u03B2eta", "beta", "\u03B6oo", "zoo", "\u03B5xit", "exit",
		"\u03BAing", "king", "\u03C7box", "xbox", "\u03B9ce", "ice",
		"\u03B1pple", "apple", "\u03C1ython", "python",

		// Other Latin forms.
		"ʏᴏᴜᴛᴜʙᴇ", "youtube",
		"ꜱᴛᴀʀ", "star",
		"\u0261ame", "game", "\u0131stanbul", "istanbul", "\u0130stanbul", "ISTANBUL",
		"straße", "strasse", "STRASSE",
		"Ørsted", "orsted", "\u0142ód\u017A", "lodz", "\u0110or\u0111e", "djordje", "\u0127ello",
		"\uFB01re", "fire", "\u210Cello", "™", "㎏",
		"Hello World", "hello_world", "HELLO.WORLD",
		"I'm_Groot", "xX_Pro_Xx", "NoobMaster69", "Dark_Knight", "D4rk",

		// Armenian.
		"\u0585\u057D", "ou", "\u0570\u0578\u0566\u0581", "hnqg",

		// Found by the cross-check with confusables.txt 15.0.0.
		"\u0185\u018D\u01BD\u0263\u026F\u028B\u029D\u1D11\u1D83\u1D8C\u1E9D\u1EFF",
		"\uA799\uA79F\uA7B5\uAB32\uAB35\uAB3D\uAB47\uAB48\uAB4E\uAB52\uAB53\uAB5A",
		"\uA798\uA7B4\uA7B2\uA7B3\u0184\u1EFE",
		"\u03C3\u03C2\u03DD\u03FB\u1D26", "\u03A3\u03F2\u03F9\u03DC\u03FA",
		"\u0433\u044C\u0461\u04BD\u050D\uA647", "\u0413\u042C\u0460\u04BC\u050C\uA646",
		"\u0561\u0563\u057C\u057F\u0584", "\u054F\u0531\u0533\u054C\u0554",
		"\u0423\u0441\u0442\u0430\u043D\u043E\u0432\u0438\u0442\u044C", "\u0433\u043E\u0440\u0430",
		// Case folding: every case form of a letter gives one key.
		"\u03A3\u039F\u03A3", "\u03C3\u03BF\u03C2", "\u03A3\u03BF\u03C2",
		"\u1C80\u1C81\u1C82\u1C83\u1C84\u1C85\u1C86\u1C87\u1C88",
		"\u0412\u0414\u041E\u0421\u0422\u0422\u042A\u0462\uA64A",
		"a\u0345", "\u1FB3", "\u1FBC", "\u03B1\u0345", "\u0131", "\u0130",
		"\u00DF", "\u1E9E", "\u01C4\u01C5\u01C6",
		"\u13A0\uAB70", "\u10D0\u1C90",
		// NFKC acts first: long s is "s"; the Greek ypogegrammeni becomes "i".
		"\u017Fun", "a\u037Ab",

		// Code points assigned after Unicode 15.0.0 are dropped.
		"ad\u1C89min", "\u1C89", "\U0001FAE9", "a\U000E0080b",
		// Private use and noncharacters are dropped too.
		"ad\uE000min", "ad\uFDD0min", "\U0010FFFF",

		// Scripts without Latin lookalikes stay as they are.
		"日本語", "名前", "한국어", "가", "ᄀ ᅡ", "ㄱㅏ",
		"مرحبا", "שלום", "नमस\u094Dत\u0947", "ไทย", "١٢٣",

		// Emoji and symbols.
		"😀", "😀admin😀", "👨\u200D👩\u200D👧", "\u2665love\u2665", "\u00F0\u0256\u2C65\u2C66\u1D7D\u0249\u019A\uA741\u0192\uA7AF",

		// Invalid UTF-8.
		"\xff", "a\xffb", "\xed\xa0\x80", "\xc3\x28", "\xf4\x90\x80\x80",
	}

	keys := make([]rune, 0, len(skeletonV1Table))
	for k := range skeletonV1Table {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		nicks = append(nicks, string(k))
	}
	return nicks
}
