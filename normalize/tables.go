package normalize

import "unicode"

// invisibleExtra lists invisible characters that are not in the Cc or Cf
// categories: the combining grapheme joiner, Hangul fillers, Khmer inherent
// vowels, Mongolian free variation selectors, the Braille blank and the
// variation selectors.
var invisibleExtra = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x034F, Hi: 0x034F, Stride: 1},
		{Lo: 0x115F, Hi: 0x1160, Stride: 1},
		{Lo: 0x17B4, Hi: 0x17B5, Stride: 1},
		{Lo: 0x180B, Hi: 0x180F, Stride: 1},
		{Lo: 0x2800, Hi: 0x2800, Stride: 1},
		{Lo: 0x3164, Hi: 0x3164, Stride: 1},
		{Lo: 0xFE00, Hi: 0xFE0F, Stride: 1},
		{Lo: 0xFFA0, Hi: 0xFFA0, Stride: 1},
	},
	R32: []unicode.Range32{
		{Lo: 0xE0100, Hi: 0xE01EF, Stride: 1},
	},
}

// IsInvisible reports whether r is an invisible character that is dropped
// without leaving a word boundary: zero-width characters, format and bidi
// marks (including U+00AD and the tag characters), control characters
// other than white space, U+034F, fillers and variation selectors.
// White-space controls such as tab and newline are not invisible: they
// separate words.
func IsInvisible(r rune) bool {
	switch {
	case unicode.Is(unicode.Cc, r):
		return !unicode.IsSpace(r)
	case unicode.Is(unicode.Cf, r):
		return true
	default:
		return unicode.Is(invisibleExtra, r)
	}
}

// DefaultSeparator reports whether r separates words: white space,
// punctuation, symbols, combining marks of every kind (Mn, Mc, Me) and
// anything else that is not a letter or a number.
func DefaultSeparator(r rune) bool {
	return !isWordRune(r)
}

// isWordRune reports whether r belongs inside a word: a letter or a number.
func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}
