// Package rule defines nickname policy rules and their file formats.
package rule

import (
	"fmt"
	"strconv"
	"strings"
)

// Action is what a rule does when it matches.
type Action uint8

// Actions. None means no decision; it is the zero value and is not a valid
// action in rule files.
const (
	None Action = iota
	Review
	Reserved
	Block
	Allow
	Off
	Candidate
)

var actionNames = [...]string{
	None:      "NONE",
	Review:    "REVIEW",
	Reserved:  "RESERVED",
	Block:     "BLOCK",
	Allow:     "ALLOW",
	Off:       "OFF",
	Candidate: "CANDIDATE",
}

// String returns the upper-case name of the action.
func (a Action) String() string {
	if int(a) < len(actionNames) {
		return actionNames[a]
	}
	return "Action(" + strconv.Itoa(int(a)) + ")"
}

// ParseAction parses an action name, ignoring case and surrounding spaces.
// NONE is rejected: a rule must carry an action.
func ParseAction(s string) (Action, error) {
	name := strings.ToUpper(strings.TrimSpace(s))
	for a := Review; a <= Candidate; a++ {
		if actionNames[a] == name {
			return a, nil
		}
	}
	return None, fmt.Errorf("unknown action %q", s)
}

// MarshalText encodes the action as its upper-case name, as in rule files.
// A value without a name is written as String gives it ("Action(9)"), which
// UnmarshalText rejects.
func (a Action) MarshalText() ([]byte, error) {
	return []byte(a.String()), nil
}

// UnmarshalText decodes an action name as ParseAction does, and also
// accepts NONE, the action of a decision without findings.
func (a *Action) UnmarshalText(b []byte) error {
	if strings.EqualFold(strings.TrimSpace(string(b)), actionNames[None]) {
		*a = None
		return nil
	}
	x, err := ParseAction(string(b))
	if err != nil {
		return err
	}
	*a = x
	return nil
}

// Decides reports whether the action produces a decision on its own:
// Review, Reserved and Block do; the rest do not.
func (a Action) Decides() bool {
	return a == Review || a == Reserved || a == Block
}

// strictness ranks deciding actions; any other action ranks as None.
func (a Action) strictness() int {
	switch a {
	case Review:
		return 1
	case Reserved:
		return 2
	case Block:
		return 3
	default:
		return 0
	}
}

// Stricter returns the stricter of two actions:
// Block > Reserved > Review > None. Actions that do not decide rank as None.
// On a tie it returns a.
func Stricter(a, b Action) Action {
	if b.strictness() > a.strictness() {
		return b
	}
	return a
}

// MatchMode says how a pattern is matched against a nickname.
type MatchMode uint8

// Match modes. The zero value is not a valid mode.
const (
	Exact MatchMode = iota + 1
	Token
	Prefix
	Suffix
	Contains
)

var matchNames = [...]string{
	Exact:    "EXACT",
	Token:    "TOKEN",
	Prefix:   "PREFIX",
	Suffix:   "SUFFIX",
	Contains: "CONTAINS",
}

// String returns the upper-case name of the match mode.
func (m MatchMode) String() string {
	if m >= Exact && int(m) < len(matchNames) {
		return matchNames[m]
	}
	return "MatchMode(" + strconv.Itoa(int(m)) + ")"
}

// ParseMatchMode parses a match mode name, ignoring case and surrounding spaces.
func ParseMatchMode(s string) (MatchMode, error) {
	name := strings.ToUpper(strings.TrimSpace(s))
	for m := Exact; m <= Contains; m++ {
		if matchNames[m] == name {
			return m, nil
		}
	}
	return 0, fmt.Errorf("unknown match mode %q", s)
}

// MarshalText encodes the match mode as its upper-case name, as in rule
// files. A value without a name is written as String gives it
// ("MatchMode(0)"), which UnmarshalText rejects.
func (m MatchMode) MarshalText() ([]byte, error) {
	return []byte(m.String()), nil
}

// UnmarshalText decodes a match mode name as ParseMatchMode does.
func (m *MatchMode) UnmarshalText(b []byte) error {
	x, err := ParseMatchMode(string(b))
	if err != nil {
		return err
	}
	*m = x
	return nil
}

// Severity grades a rule: 0 unset, 1 mild, 2 medium, 3 severe.
type Severity uint8

// MaxSeverity is the highest valid severity.
const MaxSeverity Severity = 3

// Rule is a single policy entry.
type Rule struct {
	Pattern     string // lower-case pattern without separators
	Category    string // e.g. "profanity", "politics_figure"
	Locale      string // e.g. "ru", "en"
	Source      string
	SourceURL   string
	Attribution string
	Action      Action
	Match       MatchMode
	Severity    Severity
}

// Key identifies a rule across sources: a later rule with the same key
// replaces an earlier one. It is canonical: the pattern is trimmed and
// lower-cased and the locale trimmed, as ParseCSV reads them, so a rule
// built in Go or read from a database has the key of the same CSV rule.
type Key struct {
	Locale  string
	Pattern string
	Match   MatchMode
}

// Key returns the identity of the rule.
func (r Rule) Key() Key {
	return Key{
		Locale:  strings.TrimSpace(r.Locale),
		Pattern: strings.ToLower(strings.TrimSpace(r.Pattern)),
		Match:   r.Match,
	}
}
