// Command nickguard checks nicknames against the nickguard rules, reports
// problems in rule files and measures what a rule file would hit on a list
// of nicknames before it goes live.
//
// Usage:
//
//	nickguard check  [--packs ru,en] [--rules path]... [--categories list] [--no-form] [--json] [nickname...]
//	nickguard lint   [--packs ru,en] file.csv...
//	nickguard dryrun [--packs ru,en] --rules file.csv --nicks file.txt [--top N] [--json]
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/form"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/lang/ru"
	"github.com/kad-xyz/nickguard/rule"
	"github.com/kad-xyz/nickguard/source/file"
)

// Exit codes.
const (
	exitOK    = 0 // success: every nickname passed, the files are clean
	exitFound = 1 // a nickname was flagged or a rule file has problems
	exitError = 2 // usage error or a failure to read the input
)

// defaultPacks is the value of the --packs flag when it is not given.
const defaultPacks = "ru,en"

// maxLine is the longest line accepted in nickname input.
const maxLine = 1 << 20

const usage = `Usage:
  nickguard check  [--packs ru,en] [--rules path]... [--categories list] [--no-form] [--json] [nickname...]
  nickguard lint   [--packs ru,en] file.csv...
  nickguard dryrun [--packs ru,en] --rules file.csv --nicks file.txt [--top N] [--json]
  nickguard help

Commands:
  check   check nicknames given as arguments, or read from stdin one per line,
          and print the decision for each.
          Exit code: 0 all passed, 1 some got BLOCK, RESERVED or REVIEW, 2 error.
  lint    report problems in rule files: parse errors, duplicate keys, patterns
          that change on normalization, degenerate patterns, rules that do not
          match their own pattern, rules covered by a broader rule, unknown
          locales. Exit code: 0 clean, 1 problems found, 2 error.
  dryrun  count how many nicknames of a list the rules of a file would hit,
          broken down by rule, the broadest rules first.
          Exit code: 0, or 2 on error.

Run "nickguard <command> -h" for the flags of a command.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run executes the command line args and returns the exit code. It never
// panics.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) (code int) {
	defer func() {
		if p := recover(); p != nil {
			_, _ = fmt.Fprintf(stderr, "nickguard: internal error: %v\n", p)
			code = exitError
		}
	}()
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitError
	}
	switch args[0] {
	case "check":
		return runCheck(args[1:], stdin, stdout, stderr)
	case "lint":
		return runLint(args[1:], stdout, stderr)
	case "dryrun":
		return runDryrun(args[1:], stdout, stderr)
	case "help", "-h", "-help", "--help":
		_, _ = fmt.Fprint(stdout, usage)
		return exitOK
	default:
		_, _ = fmt.Fprintf(stderr, "nickguard: unknown command %q\n\n%s", args[0], usage)
		return exitError
	}
}

// newFlagSet returns a flag set for a command that reports to stderr.
func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("nickguard "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "%s\nFlags of %s:\n", usage, name)
		fs.PrintDefaults()
	}
	return fs
}

// parseFlags parses flags that may be mixed with positional arguments and
// returns the positional ones. Everything after "--" is positional.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return pos, nil
		}
		if used := len(args) - len(rest); used > 0 && args[used-1] == "--" {
			return append(pos, rest...), nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

// flagExit returns the exit code for a flag parsing error, which the flag
// package has already reported.
func flagExit(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	return exitError
}

// usageError reports a usage error and returns its exit code.
func usageError(stderr io.Writer, err error) int {
	_, _ = fmt.Fprintf(stderr, "nickguard: %v\nRun \"nickguard help\" for usage.\n", err)
	return exitError
}

// stringList is a repeatable string flag.
type stringList []string

func (l *stringList) String() string {
	if l == nil {
		return ""
	}
	return strings.Join(*l, ",")
}

func (l *stringList) Set(s string) error {
	*l = append(*l, s)
	return nil
}

// splitList splits a comma-separated list, dropping empty items.
func splitList(s string) []string {
	var out []string
	for _, item := range strings.Split(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// selectPacks returns the language packs named in a comma-separated list.
func selectPacks(list string) ([]nickguard.Pack, error) {
	var packs []nickguard.Pack
	seen := make(map[string]bool)
	for _, name := range splitList(list) {
		name = strings.ToLower(name)
		if seen[name] {
			continue
		}
		seen[name] = true
		switch name {
		case "ru":
			packs = append(packs, ru.Pack())
		case "en":
			packs = append(packs, en.Pack())
		default:
			return nil, fmt.Errorf("unknown pack %q: want ru or en", name)
		}
	}
	if len(packs) == 0 {
		return nil, errors.New("no packs given: want ru, en or both")
	}
	return packs, nil
}

// warningLog collects the build warnings of a reload that the build in New,
// which has the pack rules only, did not already report.
type warningLog struct {
	base map[string]bool
	list []string
}

// observe is the OnReload handler.
func (w *warningLog) observe(info nickguard.ReloadInfo) {
	if info.Sources == nil {
		w.base = make(map[string]bool, len(info.Warnings))
		for _, s := range info.Warnings {
			w.base[s] = true
		}
		return
	}
	w.list = w.list[:0]
	for _, s := range info.Warnings {
		if !w.base[s] {
			w.list = append(w.list, s)
		}
	}
}

// print writes the collected warnings to w.
func (w *warningLog) print(out io.Writer) {
	for _, s := range w.list {
		_, _ = fmt.Fprintf(out, "nickguard: warning: %s\n", s)
	}
}

// readLines reads non-blank lines, dropping a trailing "\r" and a leading
// byte order mark.
func readLines(r io.Reader) ([]string, error) {
	if r == nil {
		return nil, nil
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), maxLine)
	var out []string
	for first := true; sc.Scan(); first = false {
		line := strings.TrimSuffix(sc.Text(), "\r")
		if first {
			line = strings.TrimPrefix(line, "\uFEFF")
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, line)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// readFileLines reads the non-blank lines of a file.
func readFileLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	lines, err := readLines(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return lines, nil
}

// display returns s as is when it prints on one line, and quoted otherwise.
func display(s string) string {
	if s == "" || !utf8.ValidString(s) {
		return strconv.Quote(s)
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return strconv.Quote(s)
		}
	}
	return s
}

// runCheck implements the check command.
func runCheck(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("check", stderr)
	packList := fs.String("packs", defaultPacks, "comma-separated language packs: ru, en")
	var rulePaths stringList
	fs.Var(&rulePaths, "rules", "rule file, or directory of *.csv files, added on top of the packs; repeatable")
	cats := fs.String("categories", "", "comma-separated categories to check instead of the default set; a trailing * matches a prefix")
	noForm := fs.Bool("no-form", false, "skip the form checks (length, characters, scripts)")
	asJSON := fs.Bool("json", false, "print one JSON object per nickname")
	nicks, err := parseFlags(fs, args)
	if err != nil {
		return flagExit(err)
	}

	packs, err := selectPacks(*packList)
	if err != nil {
		return usageError(stderr, err)
	}
	opts := []nickguard.Option{nickguard.WithPacks(packs...)}
	if *cats != "" {
		list := splitList(*cats)
		if len(list) == 0 {
			return usageError(stderr, errors.New("--categories: empty list"))
		}
		opts = append(opts, nickguard.WithOnlyCategories(list...))
	}
	if !*noForm {
		opts = append(opts, nickguard.WithChecks(form.Default()...))
	}
	for _, p := range rulePaths {
		opts = append(opts, nickguard.WithSources(file.New(p)))
	}
	var warns warningLog
	opts = append(opts, nickguard.WithOnReload(warns.observe))

	g, err := nickguard.New(opts...)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "nickguard: %v\n", err)
		return exitError
	}
	if len(rulePaths) > 0 {
		if err := g.Reload(context.Background()); err != nil {
			_, _ = fmt.Fprintf(stderr, "nickguard: %v\n", err)
			return exitError
		}
		warns.print(stderr)
	}

	if len(nicks) == 0 {
		if nicks, err = readLines(stdin); err != nil {
			_, _ = fmt.Fprintf(stderr, "nickguard: read nicknames: %v\n", err)
			return exitError
		}
	}

	out := bufio.NewWriter(stdout)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	code := exitOK
	for _, nick := range nicks {
		d := g.Check(nick)
		if d.Action.Decides() {
			code = exitFound
		}
		if *asJSON {
			_ = enc.Encode(toJSON(d))
		} else {
			writeText(out, d)
		}
	}
	if err := out.Flush(); err != nil {
		_, _ = fmt.Fprintf(stderr, "nickguard: write output: %v\n", err)
		return exitError
	}
	return code
}

// writeText prints a decision on one line: the nickname, the action and
// the findings separated by "; ".
func writeText(w io.Writer, d nickguard.Decision) {
	var b strings.Builder
	b.WriteString(display(d.Nick))
	b.WriteByte('\t')
	b.WriteString(d.Action.String())
	for i, f := range d.Findings {
		if i == 0 {
			b.WriteByte('\t')
		} else {
			b.WriteString("; ")
		}
		b.WriteString(describeFinding(f))
	}
	b.WriteByte('\n')
	_, _ = io.WriteString(w, b.String())
}

// describeFinding formats a finding for the text output, for example
// `BLOCK profanity "хуй" TOKEN (ru/cyr)`.
func describeFinding(f nickguard.Finding) string {
	parts := []string{f.Action.String()}
	if f.Category != "" {
		parts = append(parts, f.Category)
	}
	if f.Rule != nil {
		parts = append(parts, strconv.Quote(f.Rule.Pattern), f.Rule.Match.String())
		if f.Pack != "" || f.View != "" {
			parts = append(parts, "("+f.Pack+"/"+f.View+")")
		}
	} else {
		parts = append(parts, f.Code)
	}
	return strings.Join(parts, " ")
}

// jsonSpan is a span of runes of the nickname.
type jsonSpan struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// jsonFinding is a finding in the JSON output.
type jsonFinding struct {
	Code     string   `json:"code"`
	Action   string   `json:"action"`
	Category string   `json:"category,omitempty"`
	Severity int      `json:"severity,omitempty"`
	Pattern  string   `json:"pattern,omitempty"`
	Match    string   `json:"match,omitempty"`
	Locale   string   `json:"locale,omitempty"`
	Source   string   `json:"source,omitempty"`
	Pack     string   `json:"pack,omitempty"`
	View     string   `json:"view,omitempty"`
	Span     jsonSpan `json:"span"`
}

// jsonDecision is a decision in the JSON output.
type jsonDecision struct {
	Nick     string        `json:"nick"`
	Action   string        `json:"action"`
	Findings []jsonFinding `json:"findings"`
}

// toJSON converts a decision for the JSON output.
func toJSON(d nickguard.Decision) jsonDecision {
	out := jsonDecision{Nick: d.Nick, Action: d.Action.String(), Findings: make([]jsonFinding, 0, len(d.Findings))}
	for _, f := range d.Findings {
		jf := jsonFinding{
			Code:     f.Code,
			Action:   f.Action.String(),
			Category: f.Category,
			Severity: int(f.Severity),
			Pack:     f.Pack,
			View:     f.View,
			Span:     jsonSpan{Start: f.Span.Start, End: f.Span.End},
		}
		if f.Rule != nil {
			jf.Pattern = f.Rule.Pattern
			jf.Match = f.Rule.Match.String()
			jf.Locale = f.Rule.Locale
			jf.Source = f.Rule.Source
		}
		out.Findings = append(out.Findings, jf)
	}
	return out
}

// describeRule names a rule in messages, for example `"хуй" BLOCK TOKEN`.
func describeRule(r rule.Rule) string {
	return strconv.Quote(r.Pattern) + " " + r.Action.String() + " " + r.Match.String()
}
