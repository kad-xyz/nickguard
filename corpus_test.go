package nickguard_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/lang/ru"
	"github.com/kad-xyz/nickguard/rule"
)

// maskedLetters turns on the masked-letter group of the block corpora: the
// lines after maskedMarker ("f**k", "п*зда"). Turning it off skips them.
const maskedLetters = true

// maskedMarker starts the group of block lines that rely on masked letters;
// the group runs to the end of the file.
const maskedMarker = "#!masked"

// Minimum sizes of the corpora.
const (
	minPass  = 400
	minBlock = 150
)

// corpusEntry is one nickname of a corpus file.
type corpusEntry struct {
	line     int
	nick     string
	category string // expected category of the first finding; block files only
	masked   bool   // in the masked-letter group
}

// TestCorpus runs the reference corpora through a guard with both built-in
// packs and default settings: every nickname of pass_* must get no decision,
// every nickname of block_* must be blocked with the expected category on
// the first finding.
func TestCorpus(t *testing.T) {
	if err := ru.Err(); err != nil {
		t.Fatalf("ru pack: %v", err)
	}
	if err := en.Err(); err != nil {
		t.Fatalf("en pack: %v", err)
	}
	g, err := nickguard.New(nickguard.WithPacks(ru.Pack(), en.Pack()))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, name := range []string{"pass_ru.txt", "pass_en.txt"} {
		t.Run(strings.TrimSuffix(name, ".txt"), func(t *testing.T) {
			runPass(t, g, name)
		})
	}
	for _, name := range []string{"block_ru.txt", "block_en.txt"} {
		t.Run(strings.TrimSuffix(name, ".txt"), func(t *testing.T) {
			runBlock(t, g, name)
		})
	}
}

// runPass checks that no nickname of the file gets a decision.
func runPass(t *testing.T, g *nickguard.Guard, name string) {
	entries := readCorpus(t, name, false)
	var checked, failed, skipped int
	for _, e := range entries {
		if e.masked && !maskedLetters {
			skipped++
			continue
		}
		checked++
		d := g.Check(e.nick)
		if d.Action != rule.None {
			failed++
			t.Errorf("%s:%d: %q: want %s, got %s; findings: %s",
				name, e.line, e.nick, rule.None, d.Action, describe(d))
		}
	}
	if checked < minPass {
		t.Errorf("%s: %d nicknames checked, want at least %d", name, checked, minPass)
	}
	t.Logf("%s: %d checked, %d failed, %d skipped", name, checked, failed, skipped)
}

// runBlock checks that every nickname of the file is blocked and that the
// first finding is a rule match of the expected category.
func runBlock(t *testing.T, g *nickguard.Guard, name string) {
	entries := readCorpus(t, name, true)
	var checked, failed, skipped int
	for _, e := range entries {
		if e.masked && !maskedLetters {
			skipped++
			continue
		}
		checked++
		d := g.Check(e.nick)
		got := "-"
		if len(d.Findings) > 0 && d.Findings[0].Code == "rule.match" && d.Findings[0].Rule != nil {
			got = d.Findings[0].Rule.Category
		}
		if d.Action != rule.Block || got != e.category {
			failed++
			t.Errorf("%s:%d: %q: want %s %s, got %s %s; findings: %s",
				name, e.line, e.nick, rule.Block, e.category, d.Action, got, describe(d))
		}
	}
	if checked < minBlock {
		t.Errorf("%s: %d nicknames checked, want at least %d", name, checked, minBlock)
	}
	t.Logf("%s: %d checked, %d failed, %d skipped (masked letters)", name, checked, failed, skipped)
}

// readCorpus reads testdata/name. Empty lines and lines starting with "#"
// are skipped; the maskedMarker line starts the masked-letter group. A block
// file line is "nickname<TAB>category". Nicknames may hold Go string escapes.
func readCorpus(t *testing.T, name string, block bool) []corpusEntry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read corpus: %v", err)
	}
	var entries []corpusEntry
	seen := make(map[string]int)
	masked := false
	for i, raw := range strings.Split(string(data), "\n") {
		n := i + 1
		line := strings.TrimSuffix(raw, "\r")
		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, maskedMarker):
			masked = true
			continue
		case strings.HasPrefix(line, "#"):
			continue
		}
		e := corpusEntry{line: n, masked: masked}
		field := line
		if block {
			var ok bool
			field, e.category, ok = strings.Cut(line, "\t")
			if !ok || field == "" || e.category == "" || strings.Contains(e.category, "\t") {
				t.Errorf("%s:%d: want \"nickname<TAB>category\", got %q", name, n, line)
				continue
			}
		} else if strings.Contains(line, "\t") {
			t.Errorf("%s:%d: want a nickname without tabs, got %q", name, n, line)
			continue
		}
		nick, err := unescape(field)
		if err != nil {
			t.Errorf("%s:%d: bad escape in %q: %v", name, n, field, err)
			continue
		}
		if prev, dup := seen[nick]; dup {
			t.Errorf("%s:%d: %q repeats line %d", name, n, nick, prev)
			continue
		}
		seen[nick] = n
		e.nick = nick
		entries = append(entries, e)
	}
	return entries
}

// unescape interprets Go string escapes such as ​ in s.
func unescape(s string) (string, error) {
	if !strings.Contains(s, `\`) {
		return s, nil
	}
	return strconv.Unquote(`"` + s + `"`)
}

// describe lists the findings of d with everything needed to tune the rule
// behind each of them.
func describe(d nickguard.Decision) string {
	if len(d.Findings) == 0 {
		return "none"
	}
	runes := []rune(d.Nick)
	parts := make([]string, 0, len(d.Findings))
	for _, f := range d.Findings {
		text := ""
		if f.Span.Start >= 0 && f.Span.Start <= f.Span.End && f.Span.End <= len(runes) {
			text = string(runes[f.Span.Start:f.Span.End])
		}
		if f.Rule == nil {
			parts = append(parts, fmt.Sprintf("[%s %s span=%d..%d %q]",
				f.Code, f.Action, f.Span.Start, f.Span.End, text))
			continue
		}
		parts = append(parts, fmt.Sprintf("[%s pattern=%q match=%s category=%s view=%s/%s source=%s span=%d..%d %q]",
			f.Action, f.Rule.Pattern, f.Rule.Match, f.Rule.Category, f.Pack, f.View,
			f.Rule.Source, f.Span.Start, f.Span.End, text))
	}
	return strings.Join(parts, " ")
}
