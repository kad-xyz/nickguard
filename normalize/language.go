package normalize

// Digraph replaces the rune sequence From with To inside a view.
type Digraph struct{ From, To string }

// View is one way of folding a language: a per-rune replacement table
// followed by digraph replacements. Keys and From strings are lower case,
// since they are applied after lower-casing.
type View struct {
	Name string
	// Map replaces a rune with a string, possibly of several runes or empty.
	// Runes not in the map are kept as they are.
	Map map[rune]string
	// Digraphs are applied after Map, left to right; at each position the
	// longest matching From wins (the earlier entry on a tie).
	Digraphs []Digraph
}

// Language describes the language-specific part of normalization.
type Language struct {
	Code string
	// Alphabet reports letters that keep their marks when diacritics are
	// stripped (for example Russian "й"). Nil means no such letters.
	Alphabet func(rune) bool
	// Fold maps letters to their in-language equivalent before any view
	// is applied (for example "ё" to "е").
	Fold  map[rune]rune
	Views []View
}
