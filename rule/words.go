package rule

import "strings"

// FromWords builds rules from a plain word list. Each entry sets the match
// mode by its asterisks: "word" is Token, "*word*" is Contains, "word*" is
// Prefix and "*word" is Suffix. Patterns are trimmed and lower-cased; entries
// that are empty after that are skipped. All other fields come from defaults.
func FromWords(words []string, defaults Rule) []Rule {
	rules := make([]Rule, 0, len(words))
	for _, w := range words {
		w = strings.TrimSpace(w)
		lead := strings.HasPrefix(w, "*")
		trail := len(w) > 1 && strings.HasSuffix(w, "*")
		w = strings.TrimSuffix(strings.TrimPrefix(w, "*"), "*")
		w = strings.ToLower(strings.TrimSpace(w))
		if w == "" {
			continue
		}
		r := defaults
		r.Pattern = w
		switch {
		case lead && trail:
			r.Match = Contains
		case trail:
			r.Match = Prefix
		case lead:
			r.Match = Suffix
		default:
			r.Match = Token
		}
		rules = append(rules, r)
	}
	return rules
}
