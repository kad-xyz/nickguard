package nickguard

import (
	"sort"

	"github.com/kad-xyz/nickguard/internal/compile"

	"github.com/kad-xyz/nickguard/rule"
)

// CodeRuleMatch is the finding code of dictionary rules.
const CodeRuleMatch = "rule.match"

// SkeletonView is the View of a finding of a Reserved rule found by
// comparing lookalike keys (SkeletonV1) rather than through a view of a
// pack; its Pack is the locale of the rule.
const SkeletonView = compile.SkeletonView

// Span is a half-open range of runes of the original nickname.
type Span struct{ Start, End int }

// Finding is one reason behind a decision.
type Finding struct {
	Code     string // CodeRuleMatch or the code of a custom or form check
	Action   rule.Action
	Category string
	Severity rule.Severity
	Rule     *rule.Rule // the matched rule; nil for other findings. Do not modify.
	Span     Span       // in runes of the original nickname
	View     string     // view that found the rule, SkeletonView for a lookalike key match; "" for other findings
	Pack     string
}

// Decision is the result of checking a nickname.
type Decision struct {
	Nick   string
	Action rule.Action // the strictest action of the findings, or None
	// Findings are ordered by action strictness (Block, Reserved, Review,
	// then the rest); on a tie CodeRuleMatch findings come before other
	// codes, then by Span.Start. Findings equal on all three keys keep the
	// order they were produced in: dictionary matches first, then custom
	// checks in the order passed to WithChecks, each in the order it
	// returned them (the sort is stable).
	Findings []Finding
}

// MaskMode selects how Mask hides a span.
type MaskMode uint8

// Mask modes.
const (
	MaskAll           MaskMode = iota // hide every rune
	MaskKeepFirst                     // keep the first rune of each span
	MaskKeepFirstLast                 // keep the first and the last rune of each span
)

// Mask returns the nickname with the spans of deciding findings replaced
// by ch. Overlapping spans are merged before masking.
func (d Decision) Mask(mode MaskMode, ch rune) string {
	runes := []rune(d.Nick)
	var spans []Span
	for _, f := range d.Findings {
		if !f.Action.Decides() {
			continue
		}
		s := Span{Start: max(f.Span.Start, 0), End: min(f.Span.End, len(runes))}
		if s.Start < s.End {
			spans = append(spans, s)
		}
	}
	if len(spans) == 0 {
		return d.Nick
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	merged := spans[:1]
	for _, s := range spans[1:] {
		last := &merged[len(merged)-1]
		if s.Start <= last.End {
			last.End = max(last.End, s.End)
			continue
		}
		merged = append(merged, s)
	}
	for _, s := range merged {
		for i := s.Start; i < s.End; i++ {
			keep := (mode == MaskKeepFirst || mode == MaskKeepFirstLast) && i == s.Start ||
				mode == MaskKeepFirstLast && i == s.End-1
			if !keep {
				runes[i] = ch
			}
		}
	}
	return string(runes)
}

// strictness ranks actions for ordering: Block > Reserved > Review > rest.
func strictness(a rule.Action) int {
	switch a {
	case rule.Block:
		return 3
	case rule.Reserved:
		return 2
	case rule.Review:
		return 1
	default:
		return 0
	}
}

// decide orders the findings and builds the decision.
func decide(nick string, fs []Finding) Decision {
	sort.SliceStable(fs, func(i, j int) bool {
		a, b := &fs[i], &fs[j]
		if sa, sb := strictness(a.Action), strictness(b.Action); sa != sb {
			return sa > sb
		}
		if ma, mb := a.Code == CodeRuleMatch, b.Code == CodeRuleMatch; ma != mb {
			return ma
		}
		return a.Span.Start < b.Span.Start
	})
	d := Decision{Nick: nick, Findings: fs}
	for _, f := range fs {
		d.Action = rule.Stricter(d.Action, f.Action)
	}
	return d
}
