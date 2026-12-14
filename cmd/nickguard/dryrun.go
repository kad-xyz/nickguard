package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/rule"
	"github.com/kad-xyz/nickguard/source/file"
)

// dryrunExamples is the number of example nicknames shown per rule.
const dryrunExamples = 5

// runDryrun implements the dryrun command.
func runDryrun(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("dryrun", stderr)
	packList := fs.String("packs", defaultPacks, "comma-separated language packs: ru, en")
	rulesPath := fs.String("rules", "", "rule file, or directory of *.csv files, to measure (required)")
	nicksPath := fs.String("nicks", "", "file with nicknames, one per line (required)")
	top := fs.Int("top", 20, "show at most N rules; 0 shows all")
	asJSON := fs.Bool("json", false, "print the result as one JSON object")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return flagExit(err)
	}
	switch {
	case len(rest) > 0:
		return usageError(stderr, fmt.Errorf("dryrun: unexpected arguments: %s", strings.Join(rest, " ")))
	case *rulesPath == "":
		return usageError(stderr, errors.New("dryrun: --rules is required"))
	case *nicksPath == "":
		return usageError(stderr, errors.New("dryrun: --nicks is required"))
	case *top < 0:
		return usageError(stderr, errors.New("dryrun: --top must not be negative"))
	}
	packs, err := selectPacks(*packList)
	if err != nil {
		return usageError(stderr, err)
	}

	src := file.New(*rulesPath)
	rules, err := src.Load(context.Background())
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "nickguard: %v\n", err)
		return exitError
	}
	nicks, err := readFileLines(*nicksPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "nickguard: %v\n", err)
		return exitError
	}

	var warns warningLog
	rep, err := measure(packs, src.Name(), rules, nicks, &warns)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "nickguard: %v\n", err)
		return exitError
	}
	warns.print(stderr)

	out := bufio.NewWriter(stdout)
	if *asJSON {
		writeDryrunJSON(out, rep, *top)
	} else {
		writeDryrunText(out, rep, *top)
	}
	if err := out.Flush(); err != nil {
		_, _ = fmt.Fprintf(stderr, "nickguard: write output: %v\n", err)
		return exitError
	}
	return exitOK
}

// ruleHits counts the nicknames one rule of the file hit.
type ruleHits struct {
	rule     rule.Rule
	hits     int
	examples []string
}

// dryrunReport is the result of a dry run.
type dryrunReport struct {
	nicks int        // nicknames checked
	hit   int        // nicknames with a finding from a rule of the file
	rules []ruleHits // rules with hits, the broadest first
	quiet int        // rules that could hit but did not
}

// staticSource serves a fixed list of rules.
type staticSource struct {
	name  string
	rules []rule.Rule
}

func (s staticSource) Name() string { return s.name }

func (s staticSource) Load(context.Context) ([]rule.Rule, error) { return s.rules, nil }

// measure checks the nicknames with the packs and the rules of the file
// and counts the findings of the file rules. All categories are enabled,
// so that every rule of the file is measured, and Candidate rules are
// measured as Review. Pack rules take part in the checks, so pack Allow
// rules still apply, but their findings are not counted.
func measure(packs []nickguard.Pack, name string, rules []rule.Rule, nicks []string, warns *warningLog) (dryrunReport, error) {
	idx := make(map[rule.Key]int)
	var stats []ruleHits
	layer := make([]rule.Rule, 0, len(rules))
	for _, r := range rules {
		orig := r
		if r.Action == rule.Candidate {
			r.Action = rule.Review
		}
		layer = append(layer, r)
		k := r.Key()
		if i, ok := idx[k]; ok {
			stats[i].rule = orig // the later rule with the same key wins
			continue
		}
		idx[k] = len(stats)
		stats = append(stats, ruleHits{rule: orig})
	}

	g, err := nickguard.New(
		nickguard.WithPacks(packs...),
		nickguard.WithCategories("*"),
		nickguard.WithSources(staticSource{name: name, rules: layer}),
		nickguard.WithOnReload(warns.observe),
	)
	if err != nil {
		return dryrunReport{}, err
	}
	if err := g.Reload(context.Background()); err != nil {
		return dryrunReport{}, err
	}

	rep := dryrunReport{nicks: len(nicks)}
	seen := make([]bool, len(stats))
	var touched []int
	for _, nick := range nicks {
		touched = touched[:0]
		for _, f := range g.Check(nick).Findings {
			if f.Rule == nil {
				continue
			}
			i, ok := idx[f.Rule.Key()]
			if !ok || seen[i] {
				continue
			}
			seen[i] = true
			touched = append(touched, i)
		}
		for _, i := range touched {
			seen[i] = false
			s := &stats[i]
			s.hits++
			if len(s.examples) < dryrunExamples {
				s.examples = append(s.examples, nick)
			}
		}
		if len(touched) > 0 {
			rep.hit++
		}
	}

	for _, s := range stats {
		switch {
		case s.hits > 0:
			rep.rules = append(rep.rules, s)
		case s.rule.Action.Decides() || s.rule.Action == rule.Candidate:
			rep.quiet++
		}
	}
	sort.SliceStable(rep.rules, func(i, j int) bool { return rep.rules[i].hits > rep.rules[j].hits })
	return rep, nil
}

// percent returns n as a percentage of total.
func percent(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return 100 * float64(n) / float64(total)
}

// shown returns the rules to print under the --top limit.
func shown(rep dryrunReport, top int) []ruleHits {
	if top > 0 && len(rep.rules) > top {
		return rep.rules[:top]
	}
	return rep.rules
}

// writeDryrunText prints the report as text.
func writeDryrunText(w io.Writer, rep dryrunReport, top int) {
	_, _ = fmt.Fprintf(w, "nicknames: %d\n", rep.nicks)
	_, _ = fmt.Fprintf(w, "hit by the rules: %d (%.1f%%)\n", rep.hit, percent(rep.hit, rep.nicks))
	_, _ = fmt.Fprintf(w, "rules with hits: %d, without hits: %d\n", len(rep.rules), rep.quiet)
	list := shown(rep, top)
	if len(list) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w)
	for _, s := range list {
		r := s.rule
		ex := make([]string, len(s.examples))
		for i, n := range s.examples {
			ex[i] = display(n)
		}
		_, _ = fmt.Fprintf(w, "%6d  %s", s.hits, describeRule(r))
		if r.Category != "" {
			_, _ = fmt.Fprintf(w, " %s", r.Category)
		}
		if r.Locale != "" {
			_, _ = fmt.Fprintf(w, " %s", r.Locale)
		}
		_, _ = fmt.Fprintf(w, ": %s\n", strings.Join(ex, ", "))
	}
	if more := len(rep.rules) - len(list); more > 0 {
		_, _ = fmt.Fprintf(w, "... and %d more rules with hits\n", more)
	}
}

// jsonRuleHits is a rule in the JSON output of dryrun.
type jsonRuleHits struct {
	Pattern  string   `json:"pattern"`
	Action   string   `json:"action"`
	Match    string   `json:"match"`
	Category string   `json:"category,omitempty"`
	Locale   string   `json:"locale,omitempty"`
	Hits     int      `json:"hits"`
	Examples []string `json:"examples"`
}

// jsonDryrun is the JSON output of dryrun.
type jsonDryrun struct {
	Nicks      int            `json:"nicks"`
	Hit        int            `json:"hit"`
	RulesHit   int            `json:"rules_hit"`
	RulesQuiet int            `json:"rules_quiet"`
	Rules      []jsonRuleHits `json:"rules"`
}

// writeDryrunJSON prints the report as one JSON object.
func writeDryrunJSON(w io.Writer, rep dryrunReport, top int) {
	list := shown(rep, top)
	out := jsonDryrun{
		Nicks:      rep.nicks,
		Hit:        rep.hit,
		RulesHit:   len(rep.rules),
		RulesQuiet: rep.quiet,
		Rules:      make([]jsonRuleHits, 0, len(list)),
	}
	for _, s := range list {
		out.Rules = append(out.Rules, jsonRuleHits{
			Pattern:  s.rule.Pattern,
			Action:   s.rule.Action.String(),
			Match:    s.rule.Match.String(),
			Category: s.rule.Category,
			Locale:   s.rule.Locale,
			Hits:     s.hits,
			Examples: append([]string{}, s.examples...),
		})
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(out)
}
