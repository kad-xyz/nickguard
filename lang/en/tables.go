package en

import "github.com/kad-xyz/nickguard/normalize"

// viewLat is the name of the only view of the pack: everything that looks
// like a Latin letter is folded to that letter.
const viewLat = "lat"

// Keys are lower case: views are applied after lower-casing.

// leet maps digits and symbols that stand in for Latin letters. The
// replacements follow gosh-darnit (normalize.go); its "v" to "u" rule is
// left out on purpose, since it merges two ordinary letters.
var leet = map[rune]string{
	'4': "a", '@': "a",
	'3': "e",
	'1': "i", '!': "i",
	'0': "o",
	'5': "s", '$': "s",
	'7': "t", '+': "t",
	'8': "b",
}

// cyrillic maps Cyrillic letters that look like Latin ones, in either case
// (an upper-case lookalike such as "В" or "Н" reaches the view lower-cased).
// Sources: gosh-darnit (normalize.go) and go-profanity-out
// (data/en/replacements.go). Letters without a Latin lookalike ("б", "г")
// are left out. As with Greek, an exact upper-case twin wins: "Ӏ" is I.
var cyrillic = map[rune]string{
	'а': "a",
	'в': "b",
	'е': "e", 'ё': "e",
	'і': "i", 'ї': "i",
	'ј': "j",
	'к': "k",
	'ӏ': "i", // Ӏ
	'м': "m",
	'н': "h",
	'о': "o",
	'р': "p",
	'с': "c",
	'т': "t",
	'у': "y",
	'х': "x",
	'ѕ': "s",
	'ԁ': "d",
	'ѵ': "v",
}

// greek maps Greek letters to the Latin letters they resemble. Sources:
// gosh-darnit (normalize.go) and go-profanity-out (data/en/replacements.go).
// The view sees lower case only, so a letter whose upper-case form is an
// exact twin of a Latin capital maps to that letter ("Η" is H, so "η" maps
// to "h", not to the "n" it resembles in lower case).
var greek = map[rune]string{
	'α': "a",
	'β': "b",
	'γ': "y",
	'δ': "d",
	'ε': "e",
	'ζ': "z",
	'η': "h", // Η
	'θ': "o",
	'ι': "i",
	'κ': "k",
	'λ': "l",
	'μ': "m", // Μ
	'ν': "n", // Ν
	'ο': "o",
	'π': "n",
	'ρ': "p",
	'σ': "o",
	'ς': "s",
	'τ': "t",
	'υ': "y", // Υ
	'φ': "p",
	'χ': "x",
	'ψ': "t",
	'ω': "w",
}

// newLanguage builds a fresh copy of the language description, so that a
// caller may change its tables without affecting other callers.
//
// Circled and fullwidth letters are folded by NFKC already; they are listed
// as well so that the view works with NFKC switched off.
func newLanguage() *normalize.Language {
	m := make(map[rune]string, len(leet)+len(cyrillic)+len(greek)+2*26+10)
	for _, table := range []map[rune]string{leet, cyrillic, greek} {
		for k, v := range table {
			m[k] = v
		}
	}
	for r := 'a'; r <= 'z'; r++ {
		m['ⓐ'+(r-'a')] = string(r) // U+24D0..U+24E9
		m['ａ'+(r-'a')] = string(r) // U+FF41..U+FF5A
	}
	for r, s := range leet {
		if r >= '0' && r <= '9' {
			m['０'+(r-'0')] = s // fullwidth digits, U+FF10..U+FF19
		}
	}
	return &normalize.Language{
		Code:  packName,
		Views: []normalize.View{{Name: viewLat, Map: m}},
	}
}
