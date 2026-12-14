package nickguard

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// skeletonV1MaxPasses bounds the number of pipeline passes in SkeletonV1.
// Real input reaches a fixed point after one or two passes.
const skeletonV1MaxPasses = 8

// SkeletonV1 returns the lookalike key of a nickname: nicknames that look
// the same get the same key, so a consumer can keep the key in a column
// with a unique index and reject a nickname that only imitates a taken one.
// For example "аdmin" with a Cyrillic "а", "Admin", "adm1n", "a_d_m_i_n"
// and "ａｄｍｉｎ" all give the key of "admin".
//
// The key does not depend on language packs, options or the normalize
// package: SkeletonV1 has its own frozen pipeline and table
// (skeleton_v1_table.go). The key of a given nickname never changes; a
// different mapping would be a new function, SkeletonV2.
//
// Pipeline: invalid UTF-8 bytes become U+FFFD; code points not assigned in
// Unicode 15.0.0 are dropped; then NFKC, removal of invisible characters,
// case folding, diacritics removal (NFD, drop nonspacing marks, NFC; for
// every alphabet, so "й" becomes "и" and "ё" becomes "е"), folding of
// lookalikes to a Latin letter and removal of everything that is not a
// letter or a number. Case folding takes the lower case of the upper case
// of a rune, so that every case form of a letter gives the same key: the
// final sigma "ς" folds like "σ", the Cyrillic variant letters U+1C80 to
// U+1C88 like their usual forms, and the combining ypogegrammeni like "ι",
// also inside a precomposed letter ("ᾳ", "ᾼ" and "ΑΙ" all give "ai"). The class {1, l, i, |}
// folds to "i" and "0" to "o". There are no replacements by meaning ("3"
// stays "3"), no transliteration ("Вася" and "Vasya" differ) and repeats
// are kept ("anna" and "ana" differ). The key ignores case, so a Cyrillic,
// Greek or Armenian letter whose upper case is an exact twin of a Latin
// capital folds to that Latin letter even when its lower case looks
// different ("В" looks like "B", so "в" folds to "b"; "Η" looks like "H",
// so "η" folds to "h"): "вова" and "boba" share a key. For impersonation, a
// key that is too strict is the safe side. The pipeline is repeated until
// the result no longer changes, so the key is its own key:
// SkeletonV1(SkeletonV1(x)) == SkeletonV1(x).
//
// The character universe is frozen at Unicode 15.0.0 (the version of Go
// 1.23, the minimum of this module): the code point and category tests use
// snapshots of that version (skeleton_v1_unicode.go), so a code point
// assigned later is dropped forever instead of joining the key once the
// running Go learns about it. Two live data sources remain: case mappings
// (the standard unicode package) and NFKC, NFD and NFC
// (golang.org/x/text/unicode/norm). For code points assigned in 15.0.0
// both are fixed by the Unicode stability policies (normalization
// stability and case pair stability); a case mapping to a code point
// outside 15.0.0 is ignored. The golden test (testdata/skeleton_v1.golden)
// fails if an upgrade changes a key anyway.
//
// SkeletonV1 never panics and is safe for concurrent use.
func SkeletonV1(nick string) string {
	if skeletonV1IsASCII(nick) {
		return skeletonV1ASCII(nick)
	}
	return skeletonV1Full(strings.ToValidUTF8(nick, string(unicode.ReplacementChar)))
}

// skeletonV1Full runs the pipeline on valid UTF-8 until a fixed point. A
// pass that returns only ASCII has reached it: its runes are lower-case
// letters other than "l" and digits other than "0" and "1", which every
// step keeps as they are.
func skeletonV1Full(s string) string {
	for range skeletonV1MaxPasses {
		next := skeletonV1Pass(s)
		if next == s || skeletonV1IsASCII(next) {
			return next
		}
		s = next
	}
	return s
}

// skeletonV1IsASCII reports whether s holds only ASCII bytes.
func skeletonV1IsASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// skeletonV1ASCII is the pipeline for ASCII input, with the same result as
// skeletonV1Full: every ASCII code point is known and NFKC- and
// NFD-stable, case folding lower-cases letters, the table folds "0" to
// "o" and "1", "l" and "|" to "i", and everything but letters and digits
// is removed.
func skeletonV1ASCII(s string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if to, ok := skeletonV1Table[rune(c)]; ok {
			c = byte(to)
		}
		if ('a' <= c && c <= 'z') || ('0' <= c && c <= '9') {
			b = append(b, c)
		}
	}
	return string(b)
}

// skeletonV1Pass runs the pipeline once on valid UTF-8.
func skeletonV1Pass(s string) string {
	return skeletonV1Fold(skeletonV1Prepare(s))
}

// skeletonV1Prepare applies the steps before the lookalike table: removal
// of code points unknown to Unicode 15.0.0, NFKC, invisible removal,
// case folding and diacritics removal.
func skeletonV1Prepare(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if skeletonV1IsKnown(r) {
			b.WriteRune(r)
		}
	}
	s = norm.NFKC.String(b.String())

	b.Reset()
	b.Grow(len(s))
	for _, r := range s {
		if skeletonV1IsInvisible(r) {
			continue
		}
		b.WriteRune(skeletonV1FoldCase(r))
	}

	// Decomposition can expose a mark with a case mapping (the
	// ypogegrammeni of "ᾳ"); it is case-folded like any other rune, so it
	// becomes a letter and is kept.
	d := norm.NFD.String(b.String())
	b.Reset()
	b.Grow(len(d))
	for _, r := range d {
		if r = skeletonV1FoldCase(r); !skeletonV1IsNonspacing(r) {
			b.WriteRune(r)
		}
	}
	return norm.NFC.String(b.String())
}

// skeletonV1Fold applies the lookalike table and removes separators.
func skeletonV1Fold(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if to, ok := skeletonV1Table[r]; ok {
			r = to
		}
		if skeletonV1IsSeparator(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// skeletonV1FoldCase returns the lower case of the upper case of r. A
// mapping to a code point outside Unicode 15.0.0 is ignored.
func skeletonV1FoldCase(r rune) rune {
	if u := unicode.ToUpper(r); u != r && skeletonV1IsKnown(u) {
		r = u
	}
	if l := unicode.ToLower(r); l != r && skeletonV1IsKnown(l) {
		r = l
	}
	return r
}
