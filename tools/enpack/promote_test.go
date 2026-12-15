package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// dictEnv names a directory that holds the word lists of the junction
// check as the files "words" and "propernames"; the default is dictDir.
const (
	dictEnv = "NICKGUARD_DICT"
	dictDir = "/usr/share/dict"
)

// calibratedDicts are the SHA-256 digests of the word lists the promote
// table was calibrated against, by file name: Webster's Second
// International ("web2") and the proper names list as macOS ships them in
// /usr/share/dict, and as FreeBSD keeps them in share/dict (commit
// 4a65e12dfbaba7193e37fcd2e14fbc20776a78b9 of freebsd-src, which CI
// downloads). Other lists (the wamerican package of Debian and Ubuntu, for
// one) know other words, so the table does not hold for them.
var calibratedDicts = map[string][]string{
	"words": {
		"be41ad97963bf8dabedd5871d5d691596175269d540956b0f9965a885c2bbab9", // macOS
		"92165d95d72a67377e80052b1b9c3d63a4ac402ccd71690c89d949e809738238", // FreeBSD
	},
	"propernames": {
		"626d634b40b1ad9257d0e4f16e155ea87d258dd458e9ccf94fb84bb1b63e585a", // macOS and FreeBSD
	},
}

// minPromote is the shortest folded pattern that may become CONTAINS.
const minPromote = 6

// collapse lower-cases an ASCII word and merges runs of equal letters, as
// the lat view does; it returns "" for anything but ASCII letters.
func collapse(w string) string {
	b := make([]byte, 0, len(w))
	for i := 0; i < len(w); i++ {
		c := w[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c < 'a' || c > 'z' {
			return ""
		}
		if len(b) > 0 && b[len(b)-1] == c {
			continue
		}
		b = append(b, c)
	}
	return string(b)
}

// isVowel reports whether c is an English vowel letter.
func isVowel(c byte) bool { return strings.IndexByte("aeiou", c) >= 0 }

// forms returns a lower-case ASCII word with its common inflected forms:
// -s, -es, -ing, -ed, -er, -ers, dropping a final "e" and doubling a final
// consonant after a short vowel before a vowel ending ("make" → "making",
// "hit" → "hitting").
func forms(w string) []string {
	stem := w
	n := len(w)
	switch {
	case n > 1 && w[n-1] == 'e':
		stem = w[:n-1]
	case n >= 3 && !isVowel(w[n-1]) && strings.IndexByte("wxy", w[n-1]) < 0 &&
		isVowel(w[n-2]) && !isVowel(w[n-3]):
		stem = w + w[n-1:]
	}
	return []string{w, w + "s", w + "es", stem + "ing", stem + "ed", stem + "er", stem + "ers"}
}

// vocabulary is the set of folded words of the junction check, inflected
// forms included.
type vocabulary map[string]bool

// add records w and its inflected forms, folded. Words that do not fold to
// ASCII letters are left out.
func (v vocabulary) add(w string) {
	f := collapse(w)
	if f == "" {
		f = collapse(foldLat(w))
	}
	if f == "" {
		return
	}
	for _, x := range forms(strings.ToLower(w)) {
		if c := collapse(x); c != "" {
			v[c] = true
		}
	}
	v[f] = true
}

// splitNick splits a nickname into words at case changes, digits and
// separators.
func splitNick(s string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, string(cur))
			cur = nil
		}
	}
	rs := []rune(s)
	for i, r := range rs {
		if !unicode.IsLetter(r) {
			flush()
			continue
		}
		if i > 0 && unicode.IsUpper(r) && unicode.IsLower(rs[i-1]) {
			flush()
		}
		cur = append(cur, r)
	}
	flush()
	return out
}

// readLines returns the lines of path that are neither empty nor comments.
func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var out []string
	s := bufio.NewScanner(f)
	for s.Scan() {
		l := s.Text()
		if l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out, s.Err()
}

// loadDict reads the word list name of the directory of dictEnv (dictDir by
// default) and checks that it is one the promote table was calibrated
// against. A missing or different list skips the test, unless dictEnv was
// set: then it fails, since the list was given on purpose.
func loadDict(t *testing.T, name string) []string {
	t.Helper()
	dir, given := os.LookupEnv(dictEnv)
	if !given || dir == "" {
		dir = dictDir
	}
	stop := t.Skipf
	if given {
		stop = t.Fatalf
	}
	path := filepath.Join(dir, name)
	data, err := os.ReadFile(path)
	if err != nil {
		stop("the junction check needs %s: %v", path, err)
	}
	sum := sha256.Sum256(data)
	if !slices.Contains(calibratedDicts[name], hex.EncodeToString(sum[:])) {
		stop("the junction check is calibrated against Webster's Second International (web2) "+
			"and its proper names list as shipped in /usr/share/dict of macOS; %s is another list "+
			"(SHA-256 %x); point %s at a directory with the calibrated words and propernames", path, sum, dictEnv)
	}
	var out []string
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimSuffix(l, "\r"); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// loadVocabulary builds the vocabulary of the junction check: words of 3
// to 9 letters and proper names of the calibrated lists and the words of the
// clean corpora, each with its inflected forms.
func loadVocabulary(t *testing.T) vocabulary {
	t.Helper()
	v := make(vocabulary)
	for _, w := range loadDict(t, "words") {
		if n := len(w); n >= 3 && n <= 9 {
			v.add(w)
		}
	}
	for _, w := range loadDict(t, "propernames") {
		v.add(w)
	}
	for _, name := range []string{"pass_en.txt", "pass_ru.txt"} {
		lines, err := readLines(filepath.Join("..", "..", "testdata", name))
		if err != nil {
			t.Fatalf("read corpus: %v", err)
		}
		for _, l := range lines {
			for _, w := range splitNick(l) {
				v.add(w)
			}
		}
	}
	return v
}

// foldLat folds s in the lat view of the English pack.
func foldLat(s string) string {
	lang := en.Language()
	return string(normalize.Fold(s, lang, &lang.Views[0], normalize.DefaultOptions()).Runes)
}

// index records, for every piece (two letters or more) of the checked
// words, how it occurs in the vocabulary, with an example word.
type index struct {
	suffix, properSuffix, prefix, properPrefix, inside map[string]string
}

// newIndex scans the vocabulary for the pieces of words.
func newIndex(v vocabulary, words []string) *index {
	pieces := make(map[string]bool)
	longest := 0
	for _, w := range words {
		longest = max(longest, len(w))
		for i := 0; i < len(w); i++ {
			for j := i + 2; j <= len(w); j++ {
				pieces[w[i:j]] = true
			}
		}
	}
	ix := &index{
		suffix: map[string]string{}, properSuffix: map[string]string{},
		prefix: map[string]string{}, properPrefix: map[string]string{},
		inside: map[string]string{},
	}
	note := func(m map[string]string, k, w string) {
		if _, ok := m[k]; !ok {
			m[k] = w
		}
	}
	for w := range v {
		for i := 0; i < len(w); i++ {
			for j := i + 2; j <= len(w) && j-i <= longest; j++ {
				p := w[i:j]
				if !pieces[p] {
					continue
				}
				if j == len(w) {
					note(ix.suffix, p, w)
					if i > 0 {
						note(ix.properSuffix, p, w)
					}
				}
				if i == 0 {
					note(ix.prefix, p, w)
					if j < len(w) {
						note(ix.properPrefix, p, w)
					}
				}
				if len(p) < len(w) {
					note(ix.inside, p, w)
				}
			}
		}
	}
	return ix
}

// junction reports why a folded word would block ordinary nicknames as a
// CONTAINS rule, or "" if it would not. A word is flagged when it lies
// inside a longer vocabulary word, or when it, or it without its first or
// last letter, splits into x+y (each at least two letters) where x ends and
// y begins a vocabulary word. A cut is ignored only when x is a BLOCK
// pattern that ends no longer vocabulary word, or y is a BLOCK pattern that
// begins none: then the nickname is blocked anyway.
func junction(w string, ix *index, block map[string]bool) string {
	if vw, ok := ix.inside[w]; ok {
		return "inside " + vw
	}
	for _, s := range []string{w, w[1:], w[:len(w)-1]} {
		for i := 2; i+2 <= len(s); i++ {
			x, y := s[:i], s[i:]
			if _, ok := ix.properSuffix[x]; block[x] && !ok {
				continue
			}
			if _, ok := ix.properPrefix[y]; block[y] && !ok {
				continue
			}
			a, okX := ix.suffix[x]
			b, okY := ix.prefix[y]
			if okX && okY {
				return "cut " + x + "|" + y + " (" + a + " + " + b + ")"
			}
		}
	}
	return ""
}

// promotable reports why a BLOCK word may not become CONTAINS, or "" if it
// may: its folded pattern is at least minPromote letters long and the
// junction check does not flag it.
func promotable(f string, ix *index, block map[string]bool) string {
	if len(f) < minPromote {
		return fmt.Sprintf("folded %q is shorter than %d letters", f, minPromote)
	}
	return junction(f, ix, block)
}

// TestPromoteTable checks the promote table both ways: every word of the
// table passes the promotion rule, and every BLOCK word of the English pack
// that passes it is in the table. Words of promoteManual are BLOCK words of
// the pack promoted by decision: they are exempt from the rule but must not
// also be in promote.
func TestPromoteTable(t *testing.T) {
	block := make(map[string]bool)
	var words []string
	seen := make(map[string]bool)
	for _, r := range en.Pack().Rules {
		if r.Action != rule.Block {
			continue
		}
		block[foldLat(r.Pattern)] = true
		if (r.Match == rule.Token || r.Match == rule.Contains) && !seen[r.Pattern] {
			seen[r.Pattern] = true
			words = append(words, r.Pattern)
		}
	}
	manual := make(map[string]bool)
	for _, w := range promoteManual {
		manual[w] = true
		if !seen[w] {
			t.Errorf("promoteManual %q is not a BLOCK word of the pack", w)
		}
	}
	inTable := make(map[string]bool)
	for _, w := range promote {
		if manual[w] {
			t.Errorf("%q is in both promote and promoteManual", w)
		}
		inTable[w] = true
		if !seen[w] {
			words = append(words, w)
		}
	}
	folded := make([]string, len(words))
	for i, w := range words {
		folded[i] = foldLat(w)
	}
	v := loadVocabulary(t)
	ix := newIndex(v, folded)
	for i, w := range words {
		if manual[w] {
			continue
		}
		why := promotable(folded[i], ix, block)
		switch {
		case inTable[w] && why != "":
			t.Errorf("promote %q: %s", w, why)
		case !inTable[w] && why == "":
			t.Errorf("BLOCK word %q passes the promotion rule but is not in the promote table", w)
		}
	}
}

func TestForms(t *testing.T) {
	got := forms("hit")
	want := []string{"hit", "hits", "hites", "hitting", "hitted", "hitter", "hitters"}
	if !slices.Equal(got, want) {
		t.Errorf("forms(hit) = %v, want %v", got, want)
	}
	if got := forms("make")[3]; got != "making" {
		t.Errorf("forms(make) -ing = %q, want making", got)
	}
}

func TestJunction(t *testing.T) {
	v := make(vocabulary)
	for _, w := range []string{
		"spaghetti", "jack", "office", "grundlegend", "fell", "atelier",
		"task", "ankle", "parse", "hole", "bull", "hit", "peacock", "suck",
	} {
		v.add(w)
	}
	block := map[string]bool{"arse": true, "cock": true}
	// Each want is the start of the report; the example words after it
	// depend on map order.
	tests := map[string]string{
		"jackoff":      "cut jack|of",        // JackOffice
		"grundle":      "inside grundlegend", // Grundlegend
		"fellate":      "cut fel|ate",        // FellAtelier
		"skank":        "cut sk|ank",         // TaskAnkle
		"arseholes":    "cut arse|holes",     // ParseHoles: "arse" ends "parse"
		"cocksuckers":  "cut cock|suckers",   // PeacockSuckers: "cock" ends "peacock"
		"bullshitting": "cut buls|hiting",    // BullsHitting: inflected forms
		"zzqqxx":       "",
	}
	var words []string
	for w := range tests {
		words = append(words, foldLat(w))
	}
	ix := newIndex(v, words)
	for w, want := range tests {
		got := junction(foldLat(w), ix, block)
		if (want == "") != (got == "") || !strings.HasPrefix(got, want) {
			t.Errorf("junction(%q) = %q, want %q", w, got, want)
		}
	}

	// A cut through a BLOCK pattern that ends no longer word is ignored.
	v2 := make(vocabulary)
	v2.add("hole")
	if got := junction("arseholes", newIndex(v2, []string{"arseholes"}), block); got != "" {
		t.Errorf("junction(arseholes) without parse = %q, want none", got)
	}
}
