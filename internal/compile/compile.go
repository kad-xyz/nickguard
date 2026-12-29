// Package compile turns rule layers and language packs into an immutable
// set of per-view matchers and runs nicknames against it.
package compile

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/kad-xyz/nickguard/internal/ahocorasick"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// Warning reports a rule that was dropped or changed while building a set.
type Warning struct {
	Rule rule.Rule
	Msg  string
}

// String formats the warning for logs.
func (w Warning) String() string {
	return fmt.Sprintf("rule %q (%s %s, locale %q): %s",
		w.Rule.Pattern, w.Rule.Action, w.Rule.Match, w.Rule.Locale, w.Msg)
}

// Policy restricts which rules enter a view.
type Policy struct {
	// Actions lists the deciding actions allowed in the view; empty means
	// all. Allow rules always enter.
	Actions []rule.Action
	// MinContains is the minimum folded pattern length of a Contains rule;
	// 0 means no limit.
	MinContains int
	// Numbers makes the view a view of number codes: it admits only rules
	// whose pattern is a number, and only such views admit them.
	Numbers bool
}

// admits reports whether a rule with its own action a (as declared, before
// any category override), match mode m and folded length n, whose pattern
// is a number code or not, enters a view with this policy.
func (p Policy) admits(a rule.Action, m rule.MatchMode, n int, code bool) bool {
	if code != p.Numbers {
		return false
	}
	if m == rule.Contains && p.MinContains > 0 && n < p.MinContains {
		return false
	}
	if a == rule.Allow || len(p.Actions) == 0 {
		return true
	}
	for _, x := range p.Actions {
		if x == a {
			return true
		}
	}
	return false
}

// Pack is a language pack as seen by the compiler: its name (the locale of
// its rules), its language and the policies of its views by view name.
type Pack struct {
	Name     string
	Language *normalize.Language
	Policies map[string]Policy
}

// Config is the input of Build.
type Config struct {
	Packs []Pack
	// Layers are rule lists in order of precedence: a rule replaces an
	// earlier rule with the same key, and an Off rule removes it.
	Layers [][]rule.Rule
	// Options are the normalization options for nicknames. Patterns use the
	// same options with wildcards disabled.
	Options normalize.Options
	// Resolve returns the effective action of a deciding rule and whether
	// the rule is enabled at all. Nil keeps every rule with its own action.
	// Allow rules are never passed to Resolve.
	Resolve func(r *rule.Rule) (rule.Action, bool)
	// Skeleton returns the lookalike key of a string. When set, Reserved
	// rules also match a nickname whose whole key equals the key of their
	// pattern. Such a match carries the rule's effective action (after
	// Resolve) and the view index -1. Nicknames longer than
	// SkeletonMaxRunes runes are not compared by key. Nil disables this.
	Skeleton func(string) string
	// SplitWords lets Token, Prefix and Suffix rules other than Allow match
	// an occurrence broken by separators that is not spelled out letter by
	// letter. Number codes are not affected.
	SplitWords bool
}

// Entry is a rule compiled into one view.
type Entry struct {
	Rule   *rule.Rule  // owned by the set
	Action rule.Action // effective action: Allow or a deciding action
	Runes  []rune      // folded pattern
	Run    []int       // repeat count of each folded rune in the pattern
	Code   bool        // the pattern is a number code, matched as a whole number
}

// View is the compiled matcher of one view of one pack.
type View struct {
	Pack     string
	Name     string
	Language *normalize.Language
	View     *normalize.View

	// Entries holds every rule compiled into the view.
	Entries []Entry
	// ByLen lists entry indices by folded pattern length.
	ByLen map[int][]int

	auto   *ahocorasick.Automaton
	groups [][]int          // automaton pattern index -> entry indices
	exact  map[string][]int // folded pattern of Exact rules -> entry indices
	masked maskIndex        // entries of the masked pass (wildcard.go)
}

// Set is an immutable compiled rule set. It is safe for concurrent use.
type Set struct {
	Options    normalize.Options
	SplitWords bool // see Config.SplitWords
	Views      []View
	Rules      []rule.Rule

	skeleton *skeletonIndex // nil when no rule is compared by lookalike key
}

// kept is a rule that survived merging and validation.
type kept struct {
	rule    rule.Rule
	action  rule.Action
	views   []int // indices into Set.Views
	refused bool  // a number code dropped with a warning; matches nothing
}

// Build compiles the configuration. Problems with individual rules are
// returned as warnings; the set is always usable.
func Build(c Config) (*Set, []Warning) {
	s := &Set{Options: c.Options, SplitWords: c.SplitWords}
	var warns []Warning

	var policies []Policy // by view index
	packViews := make(map[string][]int, len(c.Packs))
	for _, p := range c.Packs {
		if p.Language == nil {
			continue
		}
		for i := range p.Language.Views {
			v := &p.Language.Views[i]
			packViews[p.Name] = append(packViews[p.Name], len(s.Views))
			s.Views = append(s.Views, View{
				Pack:     p.Name,
				Name:     v.Name,
				Language: p.Language,
				View:     v,
				ByLen:    map[int][]int{},
				exact:    map[string][]int{},
			})
			policies = append(policies, p.Policies[v.Name])
		}
	}
	allViews := make([]int, len(s.Views))
	for i := range allViews {
		allViews[i] = i
	}

	var list []kept
	for _, r := range merge(c.Layers) {
		if r.Action == rule.Off || r.Action == rule.Candidate {
			continue
		}
		if r.Action != rule.Allow && !r.Action.Decides() {
			warns = append(warns, Warning{Rule: r, Msg: "invalid action"})
			continue
		}
		if r.Match < rule.Exact || r.Match > rule.Contains {
			warns = append(warns, Warning{Rule: r, Msg: "invalid match mode"})
			continue
		}
		action := r.Action
		if action != rule.Allow && c.Resolve != nil {
			a, ok := c.Resolve(&r)
			if !ok {
				continue
			}
			action = a
		}
		views := allViews
		if loc := strings.TrimSpace(r.Locale); loc != "" {
			v, ok := packViews[loc]
			if !ok {
				warns = append(warns, Warning{Rule: r, Msg: fmt.Sprintf("locale %q is not connected", r.Locale)})
				continue
			}
			views = v
		}
		list = append(list, kept{rule: r, action: action, views: views})
	}

	// Rules is allocated once, so pointers into it stay valid.
	s.Rules = make([]rule.Rule, len(list))
	popts := c.Options
	popts.Wildcards = false
	for i := range list {
		s.Rules[i] = list[i].rule
		r := &s.Rules[i]
		var empty, single, entered bool
		code := isCode(r.Pattern, popts)
		if code && r.Match != rule.Token && r.Match != rule.Exact {
			warns = append(warns, Warning{Rule: *r, Msg: "number code needs TOKEN or EXACT: a code matches a whole number"})
			list[i].refused = true
			continue
		}
		for _, vi := range list[i].views {
			if policies[vi].Numbers != code {
				continue // not admitted whatever it folds to; saves the fold
			}
			v := &s.Views[vi]
			t := normalize.Fold(r.Pattern, v.Language, v.View, popts)
			n := len(t.Runes)
			switch {
			case n == 0:
				empty = true
				continue
			case n == 1 && r.Match != rule.Exact && r.Match != rule.Token:
				single = true
				continue
			}
			// Admission is a property of the rule: its own action decides,
			// the effective action only changes what a match reports.
			if !policies[vi].admits(r.Action, r.Match, n, code) {
				continue
			}
			entered = true
			v.ByLen[n] = append(v.ByLen[n], len(v.Entries))
			v.Entries = append(v.Entries, Entry{Rule: r, Action: list[i].action, Runes: t.Runes, Run: t.Run, Code: code})
		}
		if empty {
			warns = append(warns, Warning{Rule: *r, Msg: "pattern folds to nothing"})
		}
		if single {
			warns = append(warns, Warning{Rule: *r, Msg: "pattern folds to a single rune; " + r.Match.String() + " needs at least two"})
		}
		switch {
		case entered || empty || single:
		case code:
			warns = append(warns, Warning{Rule: *r, Msg: "number code enters no view: no view of numbers among its packs"})
			list[i].refused = true
		default:
			warns = append(warns, Warning{Rule: *r, Msg: "rule enters no view: the view policies refuse it"})
		}
	}

	for vi := range s.Views {
		s.Views[vi].index()
	}
	s.buildSkeleton(c.Skeleton, list)
	return s, warns
}

// isCode reports whether pattern is a number code: after normalization
// without a language, it is made only of decimal digits.
func isCode(pattern string, o normalize.Options) bool {
	// A letter never normalizes to a digit: most patterns stop here.
	for _, r := range pattern {
		if unicode.IsLetter(r) {
			return false
		}
	}
	t := normalize.Fold(pattern, nil, nil, o)
	if len(t.Runes) == 0 {
		return false
	}
	for _, r := range t.Runes {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// merge applies the layers in order: a later rule with the same key
// replaces the earlier one in place.
func merge(layers [][]rule.Rule) []rule.Rule {
	idx := make(map[rule.Key]int)
	var out []rule.Rule
	for _, layer := range layers {
		for _, r := range layer {
			k := r.Key()
			if i, ok := idx[k]; ok {
				out[i] = r
				continue
			}
			idx[k] = len(out)
			out = append(out, r)
		}
	}
	return out
}

// index builds the Exact table and the automaton of the view.
func (v *View) index() {
	var patterns [][]rune
	ids := make(map[string]int)
	for ei := range v.Entries {
		e := &v.Entries[ei]
		key := string(e.Runes)
		if e.Rule.Match == rule.Exact {
			v.exact[key] = append(v.exact[key], ei)
			continue
		}
		p, ok := ids[key]
		if !ok {
			p = len(patterns)
			ids[key] = p
			patterns = append(patterns, e.Runes)
			v.groups = append(v.groups, nil)
		}
		v.groups[p] = append(v.groups[p], ei)
	}
	v.auto = ahocorasick.Build(patterns)
	v.indexMasked()
}
