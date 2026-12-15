package ru

import (
	"maps"

	"github.com/kad-xyz/nickguard/normalize"
)

// View names of the Russian pack.
const (
	viewCyr = "cyr" // visual: look-alike Latin letters, digits and symbols to Cyrillic
	viewLat = "lat" // transliteration: Cyrillic to Latin, ambiguous spellings merged
	viewMix = "mix" // mixed: Latin to Cyrillic, ambiguous letters and digits read the other way than lat
	viewNum = "num" // number codes: digits kept as they are, only rules whose pattern is a number
)

// minContainsLat is the shortest folded CONTAINS pattern that takes part in
// the lat and mix views, which are coarser than cyr.
const minContainsLat = 4

// isAlphabet reports whether r is a letter of the Russian alphabet. Such
// letters keep their marks when diacritics are stripped, so "й" stays "й".
func isAlphabet(r rune) bool {
	return (r >= 'а' && r <= 'я') || (r >= 'А' && r <= 'Я') || r == 'ё' || r == 'Ё'
}

// foldTable merges letters that Russian writing uses interchangeably, and
// the Ukrainian and Belarusian "і" (which also stands for "ї" once its
// diaeresis is stripped) with its Russian counterpart "и".
var foldTable = map[rune]rune{'ё': 'е', 'і': 'и'}

// cyrMap turns Latin look-alikes, digits and symbols into Cyrillic letters.
// The Latin "i" stands for "и" like its twin "і".
var cyrMap = map[rune]string{
	'a': "а",
	'b': "в",
	'c': "с",
	'e': "е",
	'h': "н",
	'i': "и",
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

// mixMap and mixDigraphs make the mix view: Latin letters, digits and
// symbols read as Cyrillic, for words that mix two ways of disguising a
// Russian word, transliteration and look-alikes ("hyi": h transliterated,
// y a look-alike) or transliteration and digits for Cyrillic letters
// ("pi3da", "bl9t", "бл9ть"). Latin letters are transliterated as in lat,
// except the letters and digits that lat reads one way and a Cyrillic
// spelling reads another: here "y" is "у" and "c" is "с" (lat: i, k),
// "3" is "з" and "4" is "ч" (lat: e, a), "6" is "б" and "9" is "я" (lat:
// none). Cyrillic letters stay, with the letters that Latin spellings do
// not tell apart merged as in lat: "й" and "ы" into "и", "э" into "е",
// "ъ" and "ь" dropped.
//
// The Latin letters that begin a digraph are read in mixDigraphs, the rest
// here: Map runs before Digraphs.
var mixMap = map[rune]string{
	'b': "б",
	'd': "д",
	'e': "е",
	'f': "ф",
	'g': "г",
	'h': "х",
	'l': "л",
	'm': "м",
	'n': "н",
	'r': "р",
	'v': "в",
	'w': "в",
	'x': "х",
	'й': "и",
	'ы': "и",
	'э': "е",
	'ъ': "",
	'ь': "",
	'0': "о", '1': "и", '3': "з", '4': "ч", '5': "с",
	'6': "б", '7': "т", '8': "б", '9': "я",
	'@': "а", '!': "и", '$': "с", '+': "т",
}

// mixDigraphs reads the Latin letters of the mix view that may begin a
// digraph; the h of the digraphs is already "х". "y", "i" and "j" before
// "a" and "u" are "я" and "ю", as are "ia" and "iu": "blyat". "yo" is "е"
// ("ё" folded): "dolboyob". "ye" is not merged, so that "hyesos" keeps its
// "у".
var mixDigraphs = []normalize.Digraph{
	{From: "sхcх", To: "щ"},
	{From: "scх", To: "щ"},
	{From: "sх", To: "ш"},
	{From: "cх", To: "ч"},
	{From: "zх", To: "ж"},
	{From: "kх", To: "х"},
	{From: "pх", To: "ф"},
	{From: "ts", To: "ц"},
	{From: "ya", To: "я"},
	{From: "yu", To: "ю"},
	{From: "yo", To: "е"},
	{From: "ia", To: "я"},
	{From: "iu", To: "ю"},
	{From: "ja", To: "я"},
	{From: "ju", To: "ю"},
	{From: "a", To: "а"},
	{From: "c", To: "с"},
	{From: "i", To: "и"},
	{From: "j", To: "и"},
	{From: "k", To: "к"},
	{From: "o", To: "о"},
	{From: "p", To: "п"},
	{From: "s", To: "с"},
	{From: "t", To: "т"},
	{From: "u", To: "у"},
	{From: "y", To: "у"},
	{From: "z", To: "з"},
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
			{
				Name:     viewMix,
				Map:      maps.Clone(mixMap),
				Digraphs: append([]normalize.Digraph(nil), mixDigraphs...),
			},
			// The num view keeps digits, so that a code such as "228" is
			// matched as the number it is, never as letters.
			{Name: viewNum},
		},
	}
}
