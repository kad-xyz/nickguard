// Package form provides checks on the shape of a nickname: length, scripts,
// allowed characters and letters, mixed scripts, digits, separators and
// URL-like text. Each check is independent, reports findings with a stable code and
// is plugged into a guard with nickguard.WithChecks.
//
// Every check is safe for concurrent use and never panics, whatever the
// input. A check reports at most one finding per code; its Span covers the
// first offending place in the original nickname.
package form

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// Finding codes reported by the checks of this package.
const (
	CodeTooShort         = "form.too_short"
	CodeTooLong          = "form.too_long"
	CodeInvalidUTF8      = "form.invalid_utf8"
	CodeInvisibleChars   = "form.invisible_chars"
	CodeDisallowedScript = "form.disallowed_script"
	CodeDisallowedChar   = "form.disallowed_char"
	CodeMixedScripts     = "form.mixed_scripts"
	CodeDigitsOnly       = "form.digits_only"
	CodeSeparatorEdges   = "form.separator_edges"
	CodeSeparatorRun     = "form.separator_run"
	CodeURLLike          = "form.url_like"
	CodeDisallowedLetter = "form.disallowed_letter"
	CodeDigits           = "form.digits"
)

// Option configures a check.
type Option func(*check)

// WithAction sets the action of the findings a check reports. The default
// is rule.Block.
func WithAction(a rule.Action) Option {
	return func(c *check) { c.action = a }
}

// hit is a finding before the action is attached.
type hit struct {
	code string
	span nickguard.Span
}

// check is the common implementation of nickguard.Check. It is immutable
// after construction.
type check struct {
	action rule.Action
	run    func(in *nickguard.Input, orig []rune) []hit
}

func newCheck(run func(in *nickguard.Input, orig []rune) []hit, opts []Option) nickguard.Check {
	c := &check{action: rule.Block, run: run}
	for _, o := range opts {
		if o != nil {
			o(c)
		}
	}
	return c
}

// Check implements nickguard.Check.
func (c *check) Check(in *nickguard.Input) []nickguard.Finding {
	if in == nil {
		return nil
	}
	orig := in.Orig
	if orig == nil && in.Nick != "" {
		orig = []rune(in.Nick)
	}
	hits := c.run(in, orig)
	if len(hits) == 0 {
		return nil
	}
	out := make([]nickguard.Finding, len(hits))
	for i, h := range hits {
		out[i] = nickguard.Finding{Code: h.code, Action: c.action, Span: h.span}
	}
	return out
}

func one(code string, start, end int) []hit {
	return []hit{{code: code, span: nickguard.Span{Start: start, End: end}}}
}

// isWord reports whether r is a letter or a number.
func isWord(r rune) bool { return !normalize.DefaultSeparator(r) }

// isSep reports whether r is a visible separator. Invisible characters are
// left to NoInvisible and are transparent to the separator checks.
func isSep(r rune) bool { return normalize.DefaultSeparator(r) && !normalize.IsInvisible(r) }

// Length reports form.too_short when the nickname has fewer than minLen
// runes and form.too_long when it has more than maxLen runes. Every rune of
// the original nickname counts, separators included. A bound of 0 or less is
// disabled.
func Length(minLen, maxLen int, o ...Option) nickguard.Check {
	return newCheck(func(_ *nickguard.Input, orig []rune) []hit {
		var hits []hit
		if minLen > 0 && len(orig) < minLen {
			hits = append(hits, hit{code: CodeTooShort, span: nickguard.Span{Start: 0, End: len(orig)}})
		}
		if maxLen > 0 && len(orig) > maxLen {
			hits = append(hits, hit{code: CodeTooLong, span: nickguard.Span{Start: 0, End: len(orig)}})
		}
		return hits
	}, o)
}

// ValidUTF8 reports form.invalid_utf8 when the nickname contains invalid
// UTF-8 bytes. The span points at the first replacement character, or the
// whole nickname if there is none.
func ValidUTF8(o ...Option) nickguard.Check {
	return newCheck(func(in *nickguard.Input, orig []rune) []hit {
		if !in.Invalid && utf8.ValidString(in.Nick) {
			return nil
		}
		for i, r := range orig {
			if r == utf8.RuneError {
				return one(CodeInvalidUTF8, i, i+1)
			}
		}
		return one(CodeInvalidUTF8, 0, len(orig))
	}, o)
}

// NoInvisible reports form.invisible_chars for invisible and control
// characters (see normalize.IsInvisible). The span covers the first run of
// them.
func NoInvisible(o ...Option) nickguard.Check {
	return newCheck(func(_ *nickguard.Input, orig []rune) []hit {
		return firstRun(CodeInvisibleChars, orig, normalize.IsInvisible)
	}, o)
}

// Scripts reports form.disallowed_script for a letter or number whose script
// is not in allowed. Characters of the Common and Inherited scripts (ASCII
// digits, punctuation, combining marks) are always allowed. The span covers
// the first run of disallowed characters.
func Scripts(allowed []*unicode.RangeTable, o ...Option) nickguard.Check {
	tables := make([]*unicode.RangeTable, 0, len(allowed))
	for _, t := range allowed {
		if t != nil {
			tables = append(tables, t)
		}
	}
	bad := func(r rune) bool {
		if !isWord(r) || unicode.In(r, unicode.Common, unicode.Inherited) {
			return false
		}
		return !unicode.In(r, tables...)
	}
	return newCheck(func(_ *nickguard.Input, orig []rune) []hit {
		return firstRun(CodeDisallowedScript, orig, bad)
	}, o)
}

// Charset reports form.disallowed_char for a character that is not a letter,
// a decimal digit or one of the runes of extra. The span covers the first run
// of disallowed characters.
func Charset(extra string, o ...Option) nickguard.Check {
	allowed := make(map[rune]bool)
	for _, r := range extra {
		allowed[r] = true
	}
	bad := func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !allowed[r]
	}
	return newCheck(func(_ *nickguard.Input, orig []rune) []hit {
		return firstRun(CodeDisallowedChar, orig, bad)
	}, o)
}

// Letters reports form.disallowed_letter for a letter that is not in
// alphabet. Case is ignored: "ё" in alphabet admits "Ё" and the other way
// round. Characters that are not letters (digits, separators) are left to
// the other checks. The span covers the first run of disallowed letters.
func Letters(alphabet string, o ...Option) nickguard.Check {
	allowed := make(map[rune]bool)
	for _, r := range alphabet {
		allowed[r] = true
		allowed[unicode.ToLower(r)] = true
		allowed[unicode.ToUpper(r)] = true
	}
	bad := func(r rune) bool {
		if !unicode.IsLetter(r) || allowed[r] {
			return false
		}
		return !allowed[unicode.ToLower(r)] && !allowed[unicode.ToUpper(r)]
	}
	return newCheck(func(_ *nickguard.Input, orig []rune) []hit {
		return firstRun(CodeDisallowedLetter, orig, bad)
	}, o)
}

// NoDigits reports form.digits for any number (unicode.IsNumber), ASCII or
// not. The span covers the first run of numbers.
func NoDigits(o ...Option) nickguard.Check {
	return newCheck(func(_ *nickguard.Input, orig []rune) []hit {
		return firstRun(CodeDigits, orig, unicode.IsNumber)
	}, o)
}

// firstRun returns a hit covering the first run of runes for which bad is
// true, or nil.
func firstRun(code string, orig []rune, bad func(rune) bool) []hit {
	for i, r := range orig {
		if !bad(r) {
			continue
		}
		j := i + 1
		for j < len(orig) && bad(orig[j]) {
			j++
		}
		return one(code, i, j)
	}
	return nil
}

// MixScope says where NoMixedScripts looks for mixed scripts.
type MixScope uint8

// Mix scopes.
const (
	// MixWord forbids mixing inside one word; words are split by
	// separators, so "Иван_Ivan" passes.
	MixWord MixScope = iota
	// MixNick forbids mixing anywhere in the nickname.
	MixNick
)

// NoMixedScripts reports form.mixed_scripts when letters of different
// scripts meet inside one word (MixWord) or anywhere in the nickname
// (MixNick). Letters of the Common and Inherited scripts and numbers do not
// count. Invisible characters do not split words. The span covers the first
// mixed word (MixWord) or the nickname from its first to its last letter or
// number (MixNick).
func NoMixedScripts(scope MixScope, o ...Option) nickguard.Check {
	return newCheck(func(_ *nickguard.Input, orig []rune) []hit {
		start, end := -1, -1
		var first, last *unicode.RangeTable
		mixed := false
		for i, r := range orig {
			if normalize.IsInvisible(r) {
				continue
			}
			if !isWord(r) {
				if scope != MixNick {
					if mixed {
						return one(CodeMixedScripts, start, end)
					}
					start, first = -1, nil
				}
				continue
			}
			if start < 0 {
				start = i
			}
			end = i + 1
			if !unicode.IsLetter(r) || unicode.In(r, unicode.Common, unicode.Inherited) {
				continue
			}
			s := scriptOf(r, last)
			if s == nil {
				continue
			}
			last = s
			if first == nil {
				first = s
			} else if s != first {
				mixed = true
			}
		}
		if mixed {
			return one(CodeMixedScripts, start, end)
		}
		return nil
	}, o)
}

// frequentScripts are tried before the full script list.
var frequentScripts = []*unicode.RangeTable{
	unicode.Latin, unicode.Cyrillic, unicode.Greek, unicode.Han,
	unicode.Arabic, unicode.Hebrew, unicode.Armenian, unicode.Georgian,
	unicode.Hangul, unicode.Hiragana, unicode.Katakana, unicode.Thai,
	unicode.Devanagari,
}

// allScripts lists every script except Common and Inherited, in name order.
// It is built once and only read afterwards.
var allScripts = func() []*unicode.RangeTable {
	names := make([]string, 0, len(unicode.Scripts))
	for name := range unicode.Scripts {
		if name != "Common" && name != "Inherited" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	out := make([]*unicode.RangeTable, len(names))
	for i, name := range names {
		out[i] = unicode.Scripts[name]
	}
	return out
}()

// scriptOf returns the script table of r, trying hint first. It returns nil
// for a rune of no known script.
func scriptOf(r rune, hint *unicode.RangeTable) *unicode.RangeTable {
	if hint != nil && unicode.Is(hint, r) {
		return hint
	}
	for _, t := range frequentScripts {
		if unicode.Is(t, r) {
			return t
		}
	}
	for _, t := range allScripts {
		if unicode.Is(t, r) {
			return t
		}
	}
	return nil
}

// NoDigitsOnly reports form.digits_only when the nickname has numbers and no
// letters, separators aside ("12345", "123_456"). The span covers the whole
// nickname.
func NoDigitsOnly(o ...Option) nickguard.Check {
	return newCheck(func(_ *nickguard.Input, orig []rune) []hit {
		digits := false
		for _, r := range orig {
			if unicode.IsLetter(r) {
				return nil
			}
			if unicode.IsNumber(r) {
				digits = true
			}
		}
		if !digits {
			return nil
		}
		return one(CodeDigitsOnly, 0, len(orig))
	}, o)
}

// NoSeparatorEdges reports form.separator_edges when the nickname starts or
// ends with a separator (anything that is not a letter or a number).
// Invisible characters are skipped. The span covers the leading separators,
// or the trailing ones if the start is clean.
func NoSeparatorEdges(o ...Option) nickguard.Check {
	return newCheck(func(_ *nickguard.Input, orig []rune) []hit {
		n := len(orig)
		i := 0
		for i < n && normalize.IsInvisible(orig[i]) {
			i++
		}
		if i < n && isSep(orig[i]) {
			j := i
			end := i
			for j < n && normalize.DefaultSeparator(orig[j]) {
				if isSep(orig[j]) {
					end = j + 1
				}
				j++
			}
			return one(CodeSeparatorEdges, i, end)
		}
		k := n - 1
		for k >= 0 && normalize.IsInvisible(orig[k]) {
			k--
		}
		if k >= 0 && isSep(orig[k]) {
			j := k
			start := k
			for j >= 0 && normalize.DefaultSeparator(orig[j]) {
				if isSep(orig[j]) {
					start = j
				}
				j--
			}
			return one(CodeSeparatorEdges, start, k+1)
		}
		return nil
	}, o)
}

// MaxSeparatorRun reports form.separator_run when more than n separators
// stand in a row. Invisible characters neither break nor extend a run. An n
// below 0 is treated as 0, which forbids separators altogether. The span
// covers the first run that is too long.
func MaxSeparatorRun(n int, o ...Option) nickguard.Check {
	if n < 0 {
		n = 0
	}
	return newCheck(func(_ *nickguard.Input, orig []rune) []hit {
		count, start, end := 0, 0, 0
		for i, r := range orig {
			if normalize.IsInvisible(r) {
				continue
			}
			if isSep(r) {
				if count == 0 {
					start = i
				}
				count++
				end = i + 1
				continue
			}
			if count > n {
				return one(CodeSeparatorRun, start, end)
			}
			count = 0
		}
		if count > n {
			return one(CodeSeparatorRun, start, end)
		}
		return nil
	}, o)
}

// urlPrefixes are schemes and host prefixes that make a nickname URL-like.
var urlPrefixes = []string{"http:", "https:", "www."}

// topLevelDomains are common domain zones. Zones that are frequent English
// words in nicknames (me, pro, fun, live, app, dev) are left out to avoid
// false positives such as "mr.pro".
var topLevelDomains = map[string]bool{
	"com": true, "net": true, "org": true, "info": true, "biz": true,
	"ru": true, "su": true, "рф": true, "ua": true, "by": true, "kz": true,
	"uz": true, "io": true, "xyz": true, "gg": true, "tv": true, "cc": true,
	"ly": true, "co": true, "us": true, "uk": true, "de": true, "eu": true,
	"cn": true, "top": true, "online": true, "site": true, "store": true,
	"shop": true, "link": true,
}

// NoURL reports form.url_like when the nickname looks like a link: it
// starts with "http:", "https:" or "www.", contains "t.me/", or its host
// part (before the first "/") ends with a dot and a common domain zone, as
// in "site.ru". Case and invisible characters are ignored. The span covers
// the whole nickname.
func NoURL(o ...Option) nickguard.Check {
	return newCheck(func(_ *nickguard.Input, orig []rune) []hit {
		if !urlLike(orig) {
			return nil
		}
		return one(CodeURLLike, 0, len(orig))
	}, o)
}

func urlLike(orig []rune) bool {
	var b strings.Builder
	b.Grow(len(orig))
	for _, r := range orig {
		if !normalize.IsInvisible(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	s := b.String()
	for _, p := range urlPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	if strings.Contains(s, "t.me/") {
		return true
	}
	host := s
	if i := strings.IndexByte(s, '/'); i >= 0 {
		host = s[:i]
	}
	dot := strings.LastIndexByte(host, '.')
	if dot <= 0 {
		return false
	}
	return topLevelDomains[host[dot+1:]]
}

// Default returns a reasonable set of checks for nicknames: 3 to 20 runes,
// Latin and Cyrillic letters, digits, "_", "-" and ".", no mixed scripts
// inside a word, not digits only, no separators at the edges or in a row,
// nothing URL-like. Every call returns a new slice.
func Default() []nickguard.Check {
	return []nickguard.Check{
		Length(3, 20),
		ValidUTF8(),
		NoInvisible(),
		Scripts([]*unicode.RangeTable{unicode.Latin, unicode.Cyrillic}),
		Charset("_-."),
		NoMixedScripts(MixWord),
		NoDigitsOnly(),
		NoSeparatorEdges(),
		MaxSeparatorRun(1),
		NoURL(),
	}
}
