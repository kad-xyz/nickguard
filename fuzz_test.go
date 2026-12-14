package nickguard_test

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/form"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/lang/ru"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// fuzzCorpusFiles are the reference corpora whose nicknames seed the fuzz
// targets. A missing file is skipped.
var fuzzCorpusFiles = []string{"pass_ru.txt", "pass_en.txt", "block_ru.txt", "block_en.txt"}

// fuzzExtraSeeds are inputs the corpora do not cover: empty and
// separator-only nicknames, masked letters, foreign scripts, emoji with
// joiners, stacked combining marks, invalid UTF-8 and an encoded surrogate.
var fuzzExtraSeeds = []string{
	"",
	"___",
	"   ",
	"xX_ХуЙ_Xx",
	"f**k",
	"п*зда",
	"a**hole",
	"a_s_s",
	"as_s",
	"BigDick",
	"Scunthorpe",
	"Аdm1n",
	"👨‍👩‍👧",
	"مرحبا",
	"日本語",
	"é́́",
	"\xed\xa0\x80",
	"\xff\xfe",
	"a\u200bb\u200dc",
	"*?*?*?",
	strings.Repeat("ы*", 64),
	strings.Repeat("ab", 200),
}

// fuzzSeeds adds the seed inputs to f.
func fuzzSeeds(f *testing.F) {
	f.Helper()
	for _, s := range fuzzExtraSeeds {
		f.Add(s)
	}
	for _, name := range fuzzCorpusFiles {
		for _, s := range fuzzReadCorpus(filepath.Join("testdata", name)) {
			f.Add(s)
		}
	}
}

// fuzzReadCorpus returns the nicknames of a corpus file: the part of every
// non-comment line before the first tab, with Go string escapes resolved.
func fuzzReadCorpus(path string) []string {
	fh, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = fh.Close() }()
	var out []string
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		nick, _, _ := strings.Cut(line, "\t")
		if u, err := strconv.Unquote(`"` + nick + `"`); err == nil {
			nick = u
		}
		out = append(out, nick)
	}
	return out
}

var (
	fuzzGuardOnce sync.Once
	fuzzGuardVal  *nickguard.Guard
	fuzzGuardErr  error
)

// fuzzGuard returns a guard with both built-in packs, every category and the
// default form checks, built once.
func fuzzGuard(tb testing.TB) *nickguard.Guard {
	tb.Helper()
	fuzzGuardOnce.Do(func() {
		fuzzGuardVal, fuzzGuardErr = nickguard.New(
			nickguard.WithPacks(ru.Pack(), en.Pack()),
			nickguard.WithCategories("*"),
			nickguard.WithChecks(form.Default()...),
		)
	})
	if fuzzGuardErr != nil {
		tb.Fatalf("New: %v", fuzzGuardErr)
	}
	return fuzzGuardVal
}

// strictnessRank ranks deciding actions like Decision.Findings is ordered.
func strictnessRank(a rule.Action) int {
	switch a {
	case rule.Block:
		return 3
	case rule.Reserved:
		return 2
	case rule.Review:
		return 1
	default:
		return 0
	}
}

func FuzzCheck(f *testing.F) {
	fuzzSeeds(f)
	g := fuzzGuard(f)
	f.Fuzz(func(t *testing.T, nick string) {
		d := g.Check(nick)
		n := len([]rune(nick))
		if d.Nick != nick {
			t.Fatalf("Decision.Nick = %q, want %q", d.Nick, nick)
		}
		want := rule.None
		prev := 4
		for i, fd := range d.Findings {
			if fd.Span.Start < 0 || fd.Span.Start > fd.Span.End || fd.Span.End > n {
				t.Fatalf("finding %d %+v: span %v outside [0, %d]", i, fd, fd.Span, n)
			}
			if fd.Code == "" {
				t.Fatalf("finding %d has no code: %+v", i, fd)
			}
			r := strictnessRank(fd.Action)
			if r > prev {
				t.Fatalf("finding %d (%v) is stricter than the one before it", i, fd.Action)
			}
			prev = r
			want = rule.Stricter(want, fd.Action)
		}
		if d.Action != want {
			t.Fatalf("Decision.Action = %v, want %v", d.Action, want)
		}
		for _, mode := range []nickguard.MaskMode{nickguard.MaskAll, nickguard.MaskKeepFirst, nickguard.MaskKeepFirstLast} {
			if m := d.Mask(mode, '*'); utf8.RuneCountInString(m) != n {
				t.Fatalf("Mask(%d) = %q: %d runes, want %d", mode, m, utf8.RuneCountInString(m), n)
			}
		}
	})
}

func FuzzSkeletonV1(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, nick string) {
		key := nickguard.SkeletonV1(nick)
		if !utf8.ValidString(key) {
			t.Fatalf("SkeletonV1(%q) = %q: invalid UTF-8", nick, key)
		}
		if again := nickguard.SkeletonV1(nick); again != key {
			t.Fatalf("SkeletonV1(%q) is not deterministic: %q, then %q", nick, key, again)
		}
		if twice := nickguard.SkeletonV1(key); twice != key {
			t.Fatalf("SkeletonV1(SkeletonV1(%q)) = %q, want %q", nick, twice, key)
		}
	})
}

// fuzzFoldCase is one way of calling normalize.Fold.
type fuzzFoldCase struct {
	name string
	lang *normalize.Language
	view *normalize.View
	opts normalize.Options
}

// fuzzFoldCases returns every view of both built-in languages with the
// default options, plus Fold without a language and with every step off.
func fuzzFoldCases() []fuzzFoldCase {
	cases := []fuzzFoldCase{
		{name: "plain", opts: normalize.DefaultOptions()},
		{name: "raw", opts: normalize.Options{}},
	}
	for _, lang := range []*normalize.Language{ru.Language(), en.Language()} {
		for i := range lang.Views {
			cases = append(cases, fuzzFoldCase{
				name: lang.Code + "/" + lang.Views[i].Name,
				lang: lang,
				view: &lang.Views[i],
				opts: normalize.DefaultOptions(),
			})
		}
	}
	return cases
}

func FuzzFold(f *testing.F) {
	fuzzSeeds(f)
	cases := fuzzFoldCases()
	f.Fuzz(func(t *testing.T, s string) {
		n := len([]rune(s))
		for _, c := range cases {
			tx := normalize.Fold(s, c.lang, c.view, c.opts)
			if len(tx.Orig) != n {
				t.Fatalf("%s: Fold(%q): %d original runes, want %d", c.name, s, len(tx.Orig), n)
			}
			if tx.Invalid == utf8.ValidString(s) {
				t.Fatalf("%s: Fold(%q).Invalid = %v", c.name, s, tx.Invalid)
			}
			k := len(tx.Runes)
			for name, l := range map[string]int{
				"Start": len(tx.Start), "End": len(tx.End), "Run": len(tx.Run),
				"SepBefore": len(tx.SepBefore), "Wild": len(tx.Wild),
				"PieceOff": len(tx.PieceOff), "PieceNum": len(tx.PieceNum),
			} {
				if l != k {
					t.Fatalf("%s: Fold(%q): len(%s) = %d, want %d", c.name, s, name, l, k)
				}
			}
			pieces := len(tx.PieceStart)
			if len(tx.PieceEnd) != pieces || len(tx.PieceRun) != pieces {
				t.Fatalf("%s: Fold(%q): piece slices differ in length", c.name, s)
			}
			for i := 0; i < k; i++ {
				if tx.Start[i] < 0 || tx.Start[i] >= tx.End[i] || tx.End[i] > n {
					t.Fatalf("%s: Fold(%q): rune %d maps to [%d, %d) outside [0, %d]",
						c.name, s, i, tx.Start[i], tx.End[i], n)
				}
				if tx.Run[i] < 1 {
					t.Fatalf("%s: Fold(%q): Run[%d] = %d", c.name, s, i, tx.Run[i])
				}
				off, num := tx.PieceOff[i], tx.PieceNum[i]
				if off < 0 || num < 1 || off+num > pieces {
					t.Fatalf("%s: Fold(%q): rune %d has pieces [%d, %d) of %d", c.name, s, i, off, off+num, pieces)
				}
				sum := 0
				for p := off; p < off+num; p++ {
					if tx.PieceStart[p] < 0 || tx.PieceStart[p] >= tx.PieceEnd[p] || tx.PieceEnd[p] > n {
						t.Fatalf("%s: Fold(%q): piece %d maps to [%d, %d) outside [0, %d]",
							c.name, s, p, tx.PieceStart[p], tx.PieceEnd[p], n)
					}
					sum += tx.PieceRun[p]
				}
				if sum != tx.Run[i] {
					t.Fatalf("%s: Fold(%q): pieces of rune %d sum to %d, Run is %d", c.name, s, i, sum, tx.Run[i])
				}
			}
			if k > 0 && tx.SepBefore[0] {
				t.Fatalf("%s: Fold(%q): SepBefore[0] is true", c.name, s)
			}
		}
	})
}
