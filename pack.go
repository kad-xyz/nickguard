package nickguard

import (
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// ViewPolicy restricts which rules enter a view. A pack sets it per view;
// WithViewPolicy replaces it. Fields may be added: write it with field
// names (v0.1.1 added Numbers, so unkeyed literals no longer compile).
type ViewPolicy struct {
	// Actions lists the deciding actions allowed in the view; empty means
	// all. A rule is admitted by its own action, whatever WithCategoryAction
	// makes of it. Allow rules always enter.
	Actions []rule.Action
	// MinContains is the minimum folded pattern length of a Contains rule;
	// 0 means no limit.
	MinContains int
	// Numbers makes the view a view of number codes ("228"): it admits only
	// rules whose pattern is a number, made of decimal digits once
	// separators are removed, and every other view refuses such rules. A
	// code matches a whole number: no digit may stand next to it, and each
	// run of a repeated digit must be as long as in the pattern ("2228" is
	// no "228"). Separators may split it only into groups of two digits or
	// more with no other group of digits next to it across separators:
	// "14_88" matches, "2.28" and "12.14.88" do not. Only TOKEN and EXACT
	// codes are admitted. The view should keep digits as they are.
	Numbers bool
}

// Pack is a language pack: a language with its views, the restrictions of
// those views, built-in rules and category descriptions. Rules with Locale
// equal to Name are compiled into the views of this pack only.
type Pack struct {
	Name       string
	Language   *normalize.Language
	Policies   map[string]ViewPolicy // by view name
	Rules      []rule.Rule
	Categories []Category
}
