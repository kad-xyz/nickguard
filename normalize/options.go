// Package normalize folds nicknames and rule patterns into a canonical rune
// sequence while keeping a map back to the original runes. Patterns and
// nicknames go through the same Fold function, so they cannot drift apart.
package normalize

// Options switches individual normalization steps on or off. The zero value
// disables every optional step; use DefaultOptions for the usual setup.
type Options struct {
	NFKC            bool // apply Unicode NFKC
	StripInvisible  bool // drop invisible and control characters (see IsInvisible)
	Lower           bool // convert to lower case
	StripDiacritics bool // drop combining marks, except in the language alphabet
	CollapseRepeats bool // merge runs of the same rune into one
	Wildcards       bool // keep '*' and '?' inside words as masked letters

	// IsSeparator reports whether a rune separates words and is removed.
	// Nil means DefaultSeparator. It does not affect wildcard detection:
	// a mask counts only between letters or numbers (the built-in test).
	IsSeparator func(rune) bool
}

// DefaultOptions returns Options with every step enabled and the default
// separator set.
func DefaultOptions() Options {
	return Options{
		NFKC:            true,
		StripInvisible:  true,
		Lower:           true,
		StripDiacritics: true,
		CollapseRepeats: true,
		Wildcards:       true,
	}
}
