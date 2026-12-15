package nickguard

import (
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// ViewPolicy restricts which rules enter a view. A pack sets it per view;
// WithViewPolicy replaces it.
type ViewPolicy struct {
	// Actions lists the deciding actions allowed in the view; empty means
	// all. A rule is admitted by its own action, whatever WithCategoryAction
	// makes of it. Allow rules always enter.
	Actions []rule.Action
	// MinContains is the minimum folded pattern length of a Contains rule;
	// 0 means no limit.
	MinContains int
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
