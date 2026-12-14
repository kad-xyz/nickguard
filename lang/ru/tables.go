package ru

import (
	"maps"

	"github.com/kad-xyz/nickguard/normalize"
)

// View names of the Russian pack.
const (
	viewCyr = "cyr" // visual: look-alike Latin letters, digits and symbols to Cyrillic
	viewLat = "lat" // transliteration: Cyrillic to Latin, ambiguous spellings merged
)

// minContainsLat is the shortest folded CONTAINS pattern that takes part in
// the lat view, which is coarser than cyr.
const minContainsLat = 4

// isAlphabet reports whether r is a letter of the Russian alphabet. Such
// letters keep their marks when diacritics are stripped, so "й" stays "й".
func isAlphabet(r rune) bool {
	return (r >= 'а' && r <= 'я') || (r >= 'А' && r <= 'Я') || r == 'ё' || r == 'Ё'
}

// foldTable merges letters that Russian writing uses interchangeably.
var foldTable = map[rune]rune{'ё': 'е'}

// cyrMap turns Latin look-alikes, digits and symbols into Cyrillic letters.
var cyrMap = map[rune]string{
	'a': "а",
	'b': "в",
	'c': "с",
	'e': "е",
	'h': "н",
	'k': "к",
	'm': "м",
	'n': "п",
	'o': "о",
	'p': "р",
	'r': "г",
	't': "т",
	'x': "х",
	'y': "у",
	'z': "з",
	'0': "о",
	'1': "и",
	'3': "з",
	'4': "ч",
	'6': "б",
	'@': "а",
}

// latMap transliterates Cyrillic into Latin, merges the Latin letters that
// stand for the same sound: {h, x}, {i, y, j}, {v, w}, and folds digits and
// symbols that stand for Latin letters. The letter "ё" is already folded to
// "е" by the language.
var latMap = map[rune]string{
	'а': "a",
	'б': "b",
	'в': "v",
	'г': "g",
	'д': "d",
	'е': "e",
	'ж': "zh",
	'з': "z",
	'и': "i",
	'й': "i",
	'к': "k",
	'л': "l",
	'м': "m",
	'н': "n",
	'о': "o",
	'п': "p",
	'р': "r",
	'с': "s",
	'т': "t",
	'у': "u",
	'ф': "f",
	'х': "h",
	'ц': "ts",
	'ч': "ch",
	'ш': "sh",
	'щ': "sch",
	'ъ': "",
	'ы': "i",
	'ь': "",
	'э': "e",
	'ю': "iu",
	'я': "ia",
	'x': "h",
	'y': "i",
	'j': "i",
	'w': "v",
	// Digits and symbols for Latin letters, the same as in the English lat
	// view (lang/en/tables.go): "p1zda", "pid0r", "mud4k".
	'4': "a", '@': "a",
	'3': "e",
	'1': "i", '!': "i",
	'0': "o",
	'5': "s", '$': "s",
	'7': "t", '+': "t",
	'8': "b",
}

// latDigraphs merges the remaining Latin spellings: "kh" with "h", "ph"
// with "f" and a lone "c" with "k". The identity entries keep "ch" and
// "sch" intact, since the longest match wins.
var latDigraphs = []normalize.Digraph{
	{From: "sch", To: "sch"},
	{From: "ch", To: "ch"},
	{From: "kh", To: "h"},
	{From: "ph", To: "f"},
	{From: "c", To: "k"},
}

// newLanguage builds a fresh Language with its own copies of every table,
// so a caller may change them without affecting other callers.
func newLanguage() *normalize.Language {
	return &normalize.Language{
		Code:     code,
		Alphabet: isAlphabet,
		Fold:     maps.Clone(foldTable),
		Views: []normalize.View{
			{Name: viewCyr, Map: maps.Clone(cyrMap)},
			{
				Name:     viewLat,
				Map:      maps.Clone(latMap),
				Digraphs: append([]normalize.Digraph(nil), latDigraphs...),
			},
		},
	}
}
