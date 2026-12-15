package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/kad-xyz/nickguard/rule"
)

// writeFile creates dir/name with content.
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeSources lays out minimal copies of the three libraries' list files.
func fakeSources(t *testing.T) (gosh, profanity, away string) {
	t.Helper()
	root := t.TempDir()
	gosh = filepath.Join(root, "gosh")
	profanity = filepath.Join(root, "profanity")
	away = filepath.Join(root, "away")
	writeFile(t, gosh, "bad_words.go", `package goshdarnit

var wordGroups = []wordGroup{
	// General profanity
	{SeveritySevere, []string{"fuck", "fuck off", "cunt"}},
	{SeverityModerate, []string{"ass", "dick"}},
	{SeverityMild, []string{
		// A comment inside a group is not a section.
		"damn",
	}},

	// Racial slurs
	{SeverityModerate, []string{"he-she", "muppet"}},
	{SeveritySevere, []string{"heshe"}},
}
`)
	writeFile(t, profanity, "data/en/bad_words.go", `package en

var DefaultProfanities = []string{"fuck", "*sex*", "turd", "bitc\u03b7"}

var DefaultFalsePositives = []string{"lass", "ass", "damn", "grape", "explain", "saturday"}
`)
	writeFile(t, away, "profanities.go", `package goaway

var DefaultProfanities = []string{"turd", "jerk"}
`)
	writeFile(t, away, "falsepositives.go", `package goaway

var DefaultFalsePositives = []string{"grape", "scunthorpe", "tysongay"}
`)
	writeFile(t, away, "falsenegatives.go", `package goaway

var DefaultFalseNegatives = []string{"heshe"}
`)
	return gosh, profanity, away
}

// fakeTables are the hand-made tables matching fakeSources.
func fakeTables() tables {
	return tables{
		extra: map[string]markup{
			"sex":  {"sexual", 1},
			"turd": {"profanity", 1},
			"jerk": {"abuse", 2},
		},
		review:  map[string]string{"dick": "a name"},
		drop:    map[string]string{"muppet": "a brand", "tysongay": "a name"},
		promote: []string{"fuckoff"},
	}
}

func TestBuild(t *testing.T) {
	gosh, profanity, away := fakeSources(t)
	rules, dropped, err := build(gosh, profanity, away, fakeTables())
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	type row struct {
		pattern  string
		match    rule.MatchMode
		action   rule.Action
		category string
		source   string
		severity rule.Severity
	}
	var got []row
	for _, r := range rules {
		got = append(got, row{r.Pattern, r.Match, r.Action, r.Category, r.Source, r.Severity})
	}
	want := []row{
		{"jerk", rule.Token, rule.Block, "abuse", "GO_AWAY", 2},
		{"heshe", rule.Token, rule.Block, "hate_ethnic", "GOSH_DARNIT", 3},
		{"ass", rule.Token, rule.Block, "profanity", "GOSH_DARNIT", 2},
		{"cunt", rule.Token, rule.Block, "profanity", "GOSH_DARNIT", 3},
		{"damn", rule.Token, rule.Review, "profanity", "GOSH_DARNIT", 1},
		{"dick", rule.Token, rule.Review, "profanity", "GOSH_DARNIT", 2},
		{"fuck", rule.Token, rule.Block, "profanity", "GOSH_DARNIT", 3},
		{"fuckoff", rule.Contains, rule.Block, "profanity", "GOSH_DARNIT", 3},
		{"lass", rule.Contains, rule.Allow, "profanity", "PROFANITY_OUT", 0},
		{"saturday", rule.Contains, rule.Allow, "profanity", "PROFANITY_OUT", 0},
		{"scunthorpe", rule.Contains, rule.Allow, "profanity", "GO_AWAY", 0},
		{"turd", rule.Token, rule.Review, "profanity", "PROFANITY_OUT", 1},
		{"sex", rule.Contains, rule.Review, "sexual", "PROFANITY_OUT", 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rules:\n got %v\nwant %v", got, want)
	}
	wantDropped := []string{
		`GOSH_DARNIT "muppet": a brand`,
		`GO_AWAY "tysongay": a name`,
		"PROFANITY_OUT \"bitc\u03b7\": not ASCII letters and digits",
		`PROFANITY_OUT ALLOW "ass": shorter than 4 letters`,
		`PROFANITY_OUT ALLOW "damn": equal to a bad word`,
		`PROFANITY_OUT ALLOW "explain": contains no bad word`,
		`PROFANITY_OUT ALLOW "grape": contains no bad word`,
	}
	if !reflect.DeepEqual(dropped, wantDropped) {
		t.Errorf("dropped:\n got %q\nwant %q", dropped, wantDropped)
	}
	for _, r := range rules {
		if r.Locale != "en" || r.SourceURL == "" || r.Attribution == "" {
			t.Errorf("rule %q: incomplete %+v", r.Pattern, r)
		}
	}

	// A second run writes identical files.
	out1, out2 := t.TempDir(), t.TempDir()
	if err := write(out1, rules); err != nil {
		t.Fatal(err)
	}
	again, _, err := build(gosh, profanity, away, fakeTables())
	if err != nil {
		t.Fatal(err)
	}
	if err := write(out2, again); err != nil {
		t.Fatal(err)
	}
	for _, name := range outputFiles {
		a, errA := os.ReadFile(filepath.Join(out1, name))
		b, errB := os.ReadFile(filepath.Join(out2, name))
		if errA != nil || errB != nil {
			t.Fatalf("read %s: %v %v", name, errA, errB)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s differs between runs", name)
		}
	}
}

func TestBuildTableErrors(t *testing.T) {
	tests := map[string]func(*tables){
		"missing extra":  func(tb *tables) { delete(tb.extra, "turd") },
		"unused extra":   func(tb *tables) { tb.extra["unused"] = markup{"abuse", 2} },
		"unused drop":    func(tb *tables) { tb.drop["unused"] = "x" },
		"unused review":  func(tb *tables) { tb.review["unused"] = "x" },
		"review allow":   func(tb *tables) { tb.review["lass"] = "x" },
		"unused promote": func(tb *tables) { tb.promote = append(tb.promote, "unused") },
		"promote review": func(tb *tables) { tb.promote = append(tb.promote, "dick") },
		"promote allow":  func(tb *tables) { tb.promote = append(tb.promote, "lass") },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			gosh, profanity, away := fakeSources(t)
			tb := fakeTables()
			change(&tb)
			if _, _, err := build(gosh, profanity, away, tb); err == nil {
				t.Fatal("build accepted a broken table")
			}
		})
	}
}

// TestCommittedData checks the committed rule files: every pattern is ASCII,
// no dropped word is present, review overrides hold, every ALLOW rule
// contains a deciding pattern, and the files are in the generator's
// canonical form (parsing, sorting and writing them again gives the same
// bytes). Regenerating them needs the pinned clones (see the
// package comment).
func TestCommittedData(t *testing.T) {
	dir := filepath.Join("..", "..", "lang", "en", "data")
	var all []rule.Rule
	for _, name := range outputFiles {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		rules, err := rule.ParseCSV(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, r := range rules {
			if got := fileFor(r); got != name {
				t.Errorf("%s: rule %q belongs in %s", name, r.Pattern, got)
			}
		}
		all = append(all, rules...)
	}
	var deciding []string
	bad := make(map[string]bool)
	for _, r := range all {
		for _, c := range r.Pattern {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
				t.Errorf("rule %q: not ASCII letters and digits", r.Pattern)
				break
			}
		}
		if _, ok := drop[r.Pattern]; ok {
			t.Errorf("rule %q is in the drop table", r.Pattern)
		}
		if _, ok := review[r.Pattern]; ok && r.Action.Decides() && r.Action != rule.Review {
			t.Errorf("rule %q: action %s, want REVIEW", r.Pattern, r.Action)
		}
		if r.Action.Decides() {
			deciding = append(deciding, r.Pattern)
			bad[r.Pattern] = true
		}
	}
	for _, w := range promoted() {
		found := false
		for _, r := range all {
			if r.Pattern == w && r.Action == rule.Block {
				found = true
				if r.Match != rule.Contains {
					t.Errorf("promoted rule %q: match %s, want CONTAINS", w, r.Match)
				}
			}
		}
		if !found {
			t.Errorf("promoted word %q has no BLOCK rule", w)
		}
	}
	for _, r := range all {
		if r.Action != rule.Allow {
			continue
		}
		if r.Match != rule.Contains || bad[r.Pattern] || !coversAny(r.Pattern, deciding) {
			t.Errorf("ALLOW %q %s: must be CONTAINS, differ from every bad word and contain one", r.Pattern, r.Match)
		}
	}

	sortRules(all)
	out := t.TempDir()
	if err := write(out, all); err != nil {
		t.Fatal(err)
	}
	for _, name := range outputFiles {
		want, _ := os.ReadFile(filepath.Join(dir, name))
		got, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is not in canonical form", name)
		}
	}
}
