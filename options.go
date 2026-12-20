package nickguard

import (
	"fmt"
	"time"

	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// Option configures a Guard.
type Option func(*config)

// viewKey names a view of a pack.
type viewKey struct{ pack, view string }

// config collects the options passed to New.
type config struct {
	packs       []Pack
	norm        normalize.Options
	withCats    []string
	withoutCats []string
	onlyCats    []string
	onlySet     bool
	catActions  []categoryAction
	checks      []Check
	policies    map[viewKey]ViewPolicy
	splitWords  bool
	errs        []error

	sources      []Source
	onReload     func(ReloadInfo)
	pollInterval time.Duration
}

// WithPacks adds language packs. Their rules form the first rule layers,
// in the order given.
func WithPacks(p ...Pack) Option {
	return func(c *config) { c.packs = append(c.packs, p...) }
}

// WithNormalize replaces the normalization options. The default is
// normalize.DefaultOptions().
func WithNormalize(o normalize.Options) Option {
	return func(c *config) { c.norm = o }
}

// WithCategories enables categories in addition to the default set. A
// pattern ending in "*" matches every category with that prefix.
func WithCategories(patterns ...string) Option {
	return func(c *config) {
		c.checkPatterns(patterns)
		c.withCats = append(c.withCats, patterns...)
	}
}

// WithoutCategories disables categories. It applies after WithCategories.
func WithoutCategories(patterns ...string) Option {
	return func(c *config) {
		c.checkPatterns(patterns)
		c.withoutCats = append(c.withoutCats, patterns...)
	}
}

// WithOnlyCategories enables exactly the matching categories, ignoring the
// default set, WithCategories and WithoutCategories. Allow rules are not
// affected by any category option.
func WithOnlyCategories(patterns ...string) Option {
	return func(c *config) {
		c.checkPatterns(patterns)
		c.onlyCats = append(c.onlyCats, patterns...)
		c.onlySet = true
	}
}

// WithCategoryAction replaces the action of rules in matching categories.
// The last matching call wins. An action that does not decide (Allow, Off,
// Candidate, None) switches those rules off.
func WithCategoryAction(pattern string, a rule.Action) Option {
	return func(c *config) {
		c.checkPatterns([]string{pattern})
		c.catActions = append(c.catActions, categoryAction{pattern: pattern, action: a})
	}
}

// WithChecks adds custom checks. They run on every Check, in the order
// given, after the dictionary rules.
func WithChecks(cs ...Check) Option {
	return func(c *config) {
		for _, x := range cs {
			if x != nil {
				c.checks = append(c.checks, x)
			}
		}
	}
}

// WithViewPolicy replaces the restrictions the pack sets for one of its
// views. The pack and the view must exist.
func WithViewPolicy(pack, view string, p ViewPolicy) Option {
	return func(c *config) {
		if c.policies == nil {
			c.policies = make(map[viewKey]ViewPolicy)
		}
		c.policies[viewKey{pack, view}] = p
	}
}

// WithSplitWords lets TOKEN, PREFIX and SUFFIX rules match a word broken by
// separators anywhere inside it ("ху й", "sh_it"), not only one spelled out
// letter by letter ("х_у_й"). The outer edges of the match must still be
// word boundaries. ALLOW rules, number codes, CONTAINS and EXACT rules are
// not affected. The cost is that two words which join into a rule word are
// matched too. Off by default.
func WithSplitWords() Option {
	return func(c *config) { c.splitWords = true }
}

// WithSources adds rule sources. Their rules form layers after the pack
// rules, in the order given. New does not read them: the first Reload does.
func WithSources(s ...Source) Option {
	return func(c *config) {
		for _, x := range s {
			if x != nil {
				c.sources = append(c.sources, x)
			}
		}
	}
}

// WithOnReload sets a handler that receives the result of building the
// rule set: once from New, with the pack rules only, and then after every
// Reload. Calls are never concurrent and come in the order of the reloads.
// The handler runs while the reload lock is held, so it must not call
// Reload itself.
func WithOnReload(fn func(ReloadInfo)) Option {
	return func(c *config) { c.onReload = fn }
}

// WithPollInterval sets how often Run polls sources that do not implement
// Poller or whose PollInterval is not positive. The default is 30 seconds.
// Non-positive values are ignored.
func WithPollInterval(d time.Duration) Option {
	return func(c *config) {
		if d > 0 {
			c.pollInterval = d
		}
	}
}

// checkPatterns records an error for every unusable category pattern.
func (c *config) checkPatterns(patterns []string) {
	for _, p := range patterns {
		if !validCategoryPattern(p) {
			c.errs = append(c.errs, fmt.Errorf("nickguard: invalid category pattern %q", p))
		}
	}
}
