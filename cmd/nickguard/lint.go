package main

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/internal/compile"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// utf8BOM is the byte order mark a rule file may start with.
const utf8BOM = "\xEF\xBB\xBF"

// runLint implements the lint command.
func runLint(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("lint", stderr)
	packList := fs.String("packs", defaultPacks, "comma-separated language packs whose languages the rules use: ru, en")
	paths, err := parseFlags(fs, args)
	if err != nil {
		return flagExit(err)
	}
	if len(paths) == 0 {
		return usageError(stderr, errors.New("lint: no rule files given"))
	}
	packs, err := selectPacks(*packList)
	if err != nil {
		return usageError(stderr, err)
	}

	out := bufio.NewWriter(stdout)
	code := exitOK
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "nickguard: %v\n", err)
			code = exitError
			continue
		}
		issues := lintRules(data, packs)
		for _, is := range issues {
			_, _ = fmt.Fprintln(out, is.format(path))
		}
		if len(issues) > 0 && code == exitOK {
			code = exitFound
		}
	}
	if err := out.Flush(); err != nil {
		_, _ = fmt.Fprintf(stderr, "nickguard: write output: %v\n", err)
		return exitError
	}
	return code
}

// issue is a problem found in a rule file. Line 0 means the file as a whole.
type issue struct {
	line int
	msg  string
}

// format prefixes the message with the file path and the line number.
func (is issue) format(path string) string {
	if is.line > 0 {
		return path + ":" + strconv.Itoa(is.line) + ": " + is.msg
	}
	return path + ": " + is.msg
}

// row is a rule file row that parsed without errors.
type row struct {
	line int
	raw  string // the pattern as written, trimmed
	rule rule.Rule
}

// lintRules returns the problems of a rule file, ordered by line.
func lintRules(data []byte, packs []nickguard.Pack) []issue {
	var issues []issue
	if _, err := rule.ParseCSV(bytes.NewReader(data)); err != nil {
		for _, e := range splitErrors(err) {
			var pe *rule.ParseError
			if errors.As(e, &pe) {
				issues = append(issues, issue{line: pe.Line, msg: pe.Msg})
			} else {
				issues = append(issues, issue{msg: e.Error()})
			}
		}
	}
	issues = append(issues, checkRows(readRows(data), packs)...)
	sort.SliceStable(issues, func(i, j int) bool { return issues[i].line < issues[j].line })
	return issues
}

// splitErrors returns the errors joined in err.
func splitErrors(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		return j.Unwrap()
	}
	return []error{err}
}

// readRows reads the rows of a rule file that parse without errors, with
// their line numbers. Rows with errors are skipped: rule.ParseCSV reports
// them. Each row goes through rule.ParseCSV on its own, so the rules are
// exactly what the library would load.
func readRows(data []byte) []row {
	data = bytes.TrimPrefix(data, []byte(utf8BOM))
	cr := csv.NewReader(bytes.NewReader(data))
	cr.Comma = ';'
	cr.LazyQuotes = true
	cr.FieldsPerRecord = -1

	header, err := cr.Read()
	if err != nil {
		return nil
	}
	pat := -1
	for i, name := range header {
		if strings.ToLower(strings.TrimSpace(name)) == "pattern" {
			pat = i
			break
		}
	}
	if pat < 0 {
		return nil
	}
	var rows []row
	for {
		rec, err := cr.Read()
		if err != nil {
			break // io.EOF, or a read error that rule.ParseCSV reports
		}
		line, _ := cr.FieldPos(0)
		r, ok := parseRow(header, rec)
		if !ok {
			continue
		}
		raw := ""
		if pat < len(rec) {
			raw = strings.TrimSpace(rec[pat])
		}
		rows = append(rows, row{line: line, raw: raw, rule: r})
	}
	return rows
}

// parseRow parses one record under the header with rule.ParseCSV.
func parseRow(header, rec []string) (rule.Rule, bool) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	_ = w.Write(header)
	_ = w.Write(rec)
	w.Flush()
	if w.Error() != nil {
		return rule.Rule{}, false
	}
	rs, err := rule.ParseCSV(&buf)
	if err != nil || len(rs) != 1 {
		return rule.Rule{}, false
	}
	return rs[0], true
}

// candidate is a deciding rule checked for being covered by another rule.
type candidate struct {
	line   int
	rule   rule.Rule
	folded string // folded pattern without repeat collapsing
}

// checkRows finds the problems of parsed rows: duplicate keys, patterns
// that change on normalization, build warnings (degenerate patterns,
// unknown locales), rules that do not match their own pattern and rules
// covered by a broader rule.
func checkRows(rows []row, packs []nickguard.Pack) []issue {
	var issues []issue

	// Duplicate keys. The last row of a key is the rule that takes effect.
	first := make(map[rule.Key]int)
	last := make(map[rule.Key]int)
	for _, rw := range rows {
		k := rw.rule.Key()
		if l, ok := first[k]; ok {
			issues = append(issues, issue{line: rw.line, msg: fmt.Sprintf(
				"duplicate of line %d: same locale %q, pattern %q and match %s; the later rule wins",
				l, k.Locale, k.Pattern, k.Match)})
		} else {
			first[k] = rw.line
		}
		last[k] = rw.line
	}
	// effective lists the rows that take effect, in file order.
	var effective []row
	for _, rw := range rows {
		if last[rw.rule.Key()] == rw.line {
			effective = append(effective, rw)
		}
	}

	// Build the rules the way the library does. Allow and Candidate rules
	// become Block so that they are checked like the others; Off rules
	// match nothing and are left out.
	layer := make([]rule.Rule, 0, len(effective))
	for _, rw := range effective {
		r := rw.rule
		switch r.Action {
		case rule.Off:
			continue
		case rule.Allow, rule.Candidate:
			r.Action = rule.Block
		}
		layer = append(layer, r)
	}
	cfg := compile.Config{Layers: [][]rule.Rule{layer}, Options: normalize.DefaultOptions()}
	langs := make(map[string]*normalize.Language, len(packs))
	for _, p := range packs {
		// Only the views of number codes are kept: a number pattern enters
		// them alone. The other restrictions of the views are left out, so
		// that every rule is checked in every letter view.
		var pols map[string]compile.Policy
		for name, pol := range p.Policies {
			if pol.Numbers {
				if pols == nil {
					pols = make(map[string]compile.Policy)
				}
				pols[name] = compile.Policy{Numbers: true}
			}
		}
		cfg.Packs = append(cfg.Packs, compile.Pack{Name: p.Name, Language: p.Language, Policies: pols})
		langs[p.Name] = p.Language
	}
	set, warns := compile.Build(cfg)
	warned := make(map[rule.Key]bool, len(warns))
	for _, w := range warns {
		k := w.Rule.Key()
		warned[k] = true
		issues = append(issues, issue{line: last[k], msg: fmt.Sprintf(
			"rule %q %s: %s", w.Rule.Pattern, w.Rule.Match, w.Msg)})
	}

	// Rules that do not find their own pattern.
	selfMiss := make(map[rule.Key]bool)
	for _, rw := range effective {
		k := rw.rule.Key()
		if rw.rule.Action == rule.Off || warned[k] {
			continue
		}
		if !matchesSelf(set, rw.rule) {
			selfMiss[k] = true
		}
	}

	// Patterns that change on normalization: upper case, separators,
	// invisible characters, compatibility forms. A rule that also misses its
	// own pattern is reported once, here.
	plain := normalize.Options{NFKC: true, StripInvisible: true, Lower: true}
	changed := make(map[rule.Key]bool)
	for _, rw := range rows {
		folded := string(normalize.Fold(rw.raw, nil, nil, plain).Runes)
		if folded == rw.raw {
			continue
		}
		k := rw.rule.Key()
		msg := fmt.Sprintf("pattern %q changes on normalization to %q; write it in lower case without separators", rw.raw, folded)
		if selfMiss[k] && last[k] == rw.line {
			changed[k] = true
			msg += "; the rule does not match its own pattern"
		}
		issues = append(issues, issue{line: rw.line, msg: msg})
	}
	for _, rw := range effective {
		k := rw.rule.Key()
		if selfMiss[k] && !changed[k] {
			issues = append(issues, issue{line: rw.line, msg: fmt.Sprintf(
				"rule %s does not match its own pattern", describeRule(rw.rule))})
		}
	}

	// Rules covered by a broader rule with the same action.
	noCollapse := normalize.DefaultOptions()
	noCollapse.CollapseRepeats = false
	noCollapse.Wildcards = false
	var cands []candidate
	for _, rw := range effective {
		r := rw.rule
		if !r.Action.Decides() || warned[r.Key()] {
			continue
		}
		f := string(normalize.Fold(r.Pattern, langs[r.Locale], nil, noCollapse).Runes)
		if f == "" {
			continue
		}
		cands = append(cands, candidate{line: rw.line, rule: r, folded: f})
	}
	for i := range cands {
		a := &cands[i]
		for j := range cands {
			b := &cands[j]
			if i == j || !covers(b, a) {
				continue
			}
			if covers(a, b) && a.line < b.line {
				continue // equivalent rules: report the later one only
			}
			issues = append(issues, issue{line: a.line, msg: fmt.Sprintf(
				"rule %s is covered by rule %s on line %d",
				describeRule(a.rule), describeRule(b.rule), b.line)})
			break
		}
	}
	return issues
}

// matchesSelf reports whether the rule finds its own pattern used as a
// nickname.
func matchesSelf(set *compile.Set, r rule.Rule) bool {
	k := r.Key()
	for _, m := range set.Match(set.Fold(r.Pattern)) {
		if m.Entry != nil && m.Entry.Rule != nil && m.Entry.Rule.Key() == k {
			return true
		}
	}
	return false
}

// covers reports whether every nickname matched by a is also matched by b
// with the same action, locale and category:
//   - CONTAINS covers any rule whose pattern contains its pattern;
//   - PREFIX covers PREFIX and TOKEN rules whose pattern starts with its
//     pattern; SUFFIX likewise with the end;
//   - TOKEN covers the EXACT rule with the same pattern.
//
// PREFIX and SUFFIX do not cover EXACT: EXACT ignores separators, while
// they cross a separator only between single letters.
func covers(b, a *candidate) bool {
	ra, rb := &a.rule, &b.rule
	if ra.Action != rb.Action || ra.Locale != rb.Locale || ra.Category != rb.Category || ra.Key() == rb.Key() {
		return false
	}
	switch rb.Match {
	case rule.Contains:
		return strings.Contains(a.folded, b.folded)
	case rule.Prefix:
		return (ra.Match == rule.Prefix || ra.Match == rule.Token) && strings.HasPrefix(a.folded, b.folded)
	case rule.Suffix:
		return (ra.Match == rule.Suffix || ra.Match == rule.Token) && strings.HasSuffix(a.folded, b.folded)
	case rule.Token:
		return ra.Match == rule.Exact && a.folded == b.folded
	}
	return false
}
