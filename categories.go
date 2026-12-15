package nickguard

import (
	"strings"

	"github.com/kad-xyz/nickguard/rule"
)

// Category describes a rule category of a pack. The zero value of
// DefaultOff keeps the category on, as for a category no pack declares.
type Category struct {
	Name        string
	Group       string
	Description string
	DefaultOff  bool // off unless WithCategories or WithOnlyCategories turns it on
}

// categoryAction replaces the action of the rules of matching categories.
type categoryAction struct {
	pattern string
	action  rule.Action
}

// categoryFilter decides which categories are enabled and which action
// their rules take.
type categoryFilter struct {
	defaults map[string]bool // categories described by packs -> enabled by default (on if any pack has it on)
	with     []string
	without  []string
	only     []string
	onlySet  bool
	actions  []categoryAction
}

// newCategoryFilter builds the filter from the pack descriptions and the
// options.
func newCategoryFilter(packs []Pack, c *config) *categoryFilter {
	f := &categoryFilter{
		defaults: make(map[string]bool),
		with:     c.withCats,
		without:  c.withoutCats,
		only:     c.onlyCats,
		onlySet:  c.onlySet,
		actions:  c.catActions,
	}
	for _, p := range packs {
		for _, cat := range p.Categories {
			f.defaults[cat.Name] = f.defaults[cat.Name] || !cat.DefaultOff
		}
	}
	return f
}

// enabled reports whether rules of the category take part in matching.
// WithOnlyCategories replaces everything; otherwise the default set is
// extended by WithCategories and then reduced by WithoutCategories. A
// category that no pack describes is enabled by default.
func (f *categoryFilter) enabled(cat string) bool {
	if f.onlySet {
		return matchAny(f.only, cat)
	}
	on, known := f.defaults[cat]
	if !known {
		on = true
	}
	if matchAny(f.with, cat) {
		on = true
	}
	if matchAny(f.without, cat) {
		on = false
	}
	return on
}

// resolve returns the effective action of a deciding rule and whether it
// is enabled. The last matching WithCategoryAction wins; an override with
// an action that does not decide switches the rule off.
func (f *categoryFilter) resolve(r *rule.Rule) (rule.Action, bool) {
	if !f.enabled(r.Category) {
		return rule.None, false
	}
	a := r.Action
	for _, ca := range f.actions {
		if matchCategory(ca.pattern, r.Category) {
			a = ca.action
		}
	}
	if !a.Decides() {
		return rule.None, false
	}
	return a, true
}

// matchCategory reports whether a category pattern matches name. A
// trailing "*" makes the rest of the pattern a prefix.
func matchCategory(pattern, name string) bool {
	if p, ok := strings.CutSuffix(pattern, "*"); ok {
		return strings.HasPrefix(name, p)
	}
	return pattern == name
}

// matchAny reports whether any of the patterns matches name.
func matchAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if matchCategory(p, name) {
			return true
		}
	}
	return false
}

// validCategoryPattern reports whether p is a usable category pattern: not
// empty and with "*" at most at the end.
func validCategoryPattern(p string) bool {
	if p == "" {
		return false
	}
	i := strings.IndexByte(p, '*')
	return i < 0 || i == len(p)-1
}
