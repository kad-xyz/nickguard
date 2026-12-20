// Package nickguard decides whether a nickname is acceptable: it matches
// dictionary rules through language-specific views and runs custom checks.
package nickguard

import (
	"errors"
	"fmt"
	"sync/atomic"
	"unicode/utf8"

	"github.com/kad-xyz/nickguard/internal/compile"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// ViewText is a nickname folded by one view of one pack.
type ViewText struct {
	Pack, View string
	Text       normalize.Text
}

// Input is what custom checks receive: the nickname, its runes and its
// folded form in every view. Checks must not modify it.
type Input struct {
	Nick    string
	Orig    []rune // the nickname as runes; invalid bytes become U+FFFD
	Invalid bool   // the nickname contains invalid UTF-8
	Views   []ViewText
}

// Check is a custom check. It runs on every nickname and must be safe for
// concurrent use. A panic in a check is not recovered: it propagates to the
// caller of Guard.Check.
type Check interface {
	Check(in *Input) []Finding
}

// state is an immutable compiled configuration.
type state struct {
	set *compile.Set
}

// Guard checks nicknames. It is safe for concurrent use.
type Guard struct {
	cfg    config
	state  atomic.Pointer[state]
	reload reloader
}

// New builds a Guard from the options. It does no I/O.
func New(opts ...Option) (*Guard, error) {
	cfg := config{norm: normalize.DefaultOptions()}
	for _, o := range opts {
		if o != nil {
			o(&cfg)
		}
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	g := &Guard{cfg: cfg}
	if err := g.setup(); err != nil {
		return nil, err
	}
	return g, nil
}

// validate reports problems found in the options.
func (c *config) validate() error {
	errs := append([]error(nil), c.errs...)
	seen := make(map[string]bool, len(c.packs))
	views := make(map[viewKey]bool)
	for _, p := range c.packs {
		switch {
		case p.Name == "":
			errs = append(errs, errors.New("nickguard: pack without a name"))
		case seen[p.Name]:
			errs = append(errs, fmt.Errorf("nickguard: pack %q added twice", p.Name))
		case p.Language == nil:
			errs = append(errs, fmt.Errorf("nickguard: pack %q has no language", p.Name))
		}
		seen[p.Name] = true
		if p.Language != nil {
			for _, v := range p.Language.Views {
				views[viewKey{p.Name, v.Name}] = true
			}
		}
	}
	for k := range c.policies {
		if !views[k] {
			errs = append(errs, fmt.Errorf("nickguard: view policy for unknown view %q of pack %q", k.view, k.pack))
		}
	}
	return errors.Join(errs...)
}

// packLayers returns the built-in rules of the packs as rule layers.
func (g *Guard) packLayers() [][]rule.Rule {
	layers := make([][]rule.Rule, 0, len(g.cfg.packs))
	for _, p := range g.cfg.packs {
		layers = append(layers, p.Rules)
	}
	return layers
}

// compileConfig translates the configuration for the compiler.
func (g *Guard) compileConfig(layers [][]rule.Rule) compile.Config {
	c := &g.cfg
	packs := make([]compile.Pack, 0, len(c.packs))
	for _, p := range c.packs {
		cp := compile.Pack{Name: p.Name, Language: p.Language, Policies: map[string]compile.Policy{}}
		if p.Language != nil {
			for _, v := range p.Language.Views {
				pol, ok := c.policies[viewKey{p.Name, v.Name}]
				if !ok {
					pol = p.Policies[v.Name]
				}
				cp.Policies[v.Name] = compile.Policy{
					Actions:     append([]rule.Action(nil), pol.Actions...),
					MinContains: pol.MinContains,
					Numbers:     pol.Numbers,
				}
			}
		}
		packs = append(packs, cp)
	}
	return compile.Config{
		Packs:      packs,
		Layers:     layers,
		Options:    c.norm,
		Resolve:    newCategoryFilter(c.packs, c).resolve,
		Skeleton:   SkeletonV1,
		SplitWords: c.splitWords,
	}
}

// Check checks a nickname. It does not panic on any input, though a panic
// in a custom check propagates, and it is safe for concurrent use. A Guard
// not created by New returns an empty decision.
//
// Work and memory grow linearly with the length of the nickname, with a
// large factor: about 600 MB is allocated for 1 MB of input. Limit the
// length before calling Check; form.Length reports a long nickname, but
// only after the work is done.
func (g *Guard) Check(nick string) Decision {
	if g == nil {
		return Decision{Nick: nick}
	}
	st := g.state.Load()
	if st == nil {
		return Decision{Nick: nick}
	}
	set := st.set

	texts := set.Fold(nick)
	in := &Input{Nick: nick, Invalid: !utf8.ValidString(nick)}
	if len(texts) > 0 {
		in.Orig = texts[0].Orig
	} else {
		in.Orig = []rune(nick)
	}
	in.Views = make([]ViewText, len(texts))
	for i := range texts {
		in.Views[i] = ViewText{Pack: set.Views[i].Pack, View: set.Views[i].Name, Text: texts[i]}
	}

	matches := set.Match(texts)
	findings := make([]Finding, 0, len(matches))
	for _, m := range matches {
		r := m.Entry.Rule
		pack, view := set.ViewName(m)
		findings = append(findings, Finding{
			Code:     CodeRuleMatch,
			Action:   m.Entry.Action,
			Category: r.Category,
			Severity: r.Severity,
			Rule:     r,
			Span:     Span{Start: m.Span.Start, End: m.Span.End},
			View:     view,
			Pack:     pack,
		})
	}
	for _, c := range g.cfg.checks {
		findings = append(findings, c.Check(in)...)
	}
	return decide(nick, findings)
}
