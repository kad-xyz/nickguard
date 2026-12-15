package rule

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Column names of the rule file.
const (
	colPattern     = "pattern"
	colAction      = "action"
	colMatch       = "match"
	colCategory    = "category"
	colLocale      = "locale"
	colSource      = "source"
	colSourceURL   = "source_url"
	colAttribution = "attribution"
	colSeverity    = "severity"
)

// requiredColumns must be present in the header.
var requiredColumns = []string{colPattern, colAction, colMatch}

// writeColumns is the column order produced by WriteCSV.
var writeColumns = []string{
	colPattern, colAction, colMatch, colCategory, colLocale,
	colSource, colSourceURL, colAttribution, colSeverity,
}

const utf8BOM = "\xEF\xBB\xBF"

// ParseError reports a problem in a rule file. Line is the 1-based line
// number; 0 means the problem concerns the file as a whole.
type ParseError struct {
	Line int
	Msg  string
}

// Error implements error.
func (e *ParseError) Error() string {
	if e.Line > 0 {
		return "line " + strconv.Itoa(e.Line) + ": " + e.Msg
	}
	return e.Msg
}

// ParseCSV reads rules from a semicolon-separated file with a header row.
// A leading UTF-8 BOM is skipped and columns are found by header name.
// Column names without the "x_" prefix are reserved for the format; notes
// for people belong in columns whose name starts with "x_". Unknown columns
// are ignored, with or without the prefix, but a later version may give
// meaning to an unprefixed name. The pattern, action and match columns are
// required; severity is optional. Patterns are trimmed and lower-cased.
//
// All problems are reported together via errors.Join; each one is a
// *ParseError. Rules are returned only when there are no errors.
func ParseCSV(r io.Reader) ([]Rule, error) {
	br := bufio.NewReader(r)
	if b, err := br.Peek(len(utf8BOM)); err == nil && string(b) == utf8BOM {
		if _, err := br.Discard(len(utf8BOM)); err != nil {
			return nil, errors.Join(&ParseError{Msg: err.Error()})
		}
	}

	cr := csv.NewReader(br)
	cr.Comma = ';'
	cr.LazyQuotes = true
	cr.FieldsPerRecord = -1

	header, err := cr.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.Join(&ParseError{Msg: "missing header"})
		}
		return nil, errors.Join(readError(err))
	}
	cols, err := headerIndex(header)
	if err != nil {
		return nil, err
	}

	var (
		rules []Rule
		errs  []error
	)
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			errs = append(errs, readError(err))
			break
		}
		line, _ := cr.FieldPos(0)
		rule, err := parseRecord(rec, cols)
		if err != nil {
			errs = append(errs, &ParseError{Line: line, Msg: err.Error()})
			continue
		}
		rules = append(rules, rule)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return rules, nil
}

// readError converts an error from the CSV reader into a *ParseError.
func readError(err error) *ParseError {
	var ce *csv.ParseError
	if errors.As(err, &ce) {
		return &ParseError{Line: ce.Line, Msg: ce.Err.Error()}
	}
	return &ParseError{Msg: err.Error()}
}

// headerIndex maps column names to their positions.
func headerIndex(header []string) (map[string]int, error) {
	cols := make(map[string]int, len(header))
	var errs []error
	for i, name := range header {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		if _, dup := cols[name]; dup {
			errs = append(errs, &ParseError{Line: 1, Msg: fmt.Sprintf("duplicate column %q", name)})
			continue
		}
		cols[name] = i
	}
	for _, name := range requiredColumns {
		if _, ok := cols[name]; !ok {
			errs = append(errs, &ParseError{Msg: fmt.Sprintf("missing column %q", name)})
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return cols, nil
}

// parseRecord builds a rule from one data row.
func parseRecord(rec []string, cols map[string]int) (Rule, error) {
	field := func(name string) string {
		i, ok := cols[name]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}

	r := Rule{
		Pattern:     strings.ToLower(field(colPattern)),
		Category:    field(colCategory),
		Locale:      field(colLocale),
		Source:      field(colSource),
		SourceURL:   field(colSourceURL),
		Attribution: field(colAttribution),
	}
	if r.Pattern == "" {
		return Rule{}, errors.New("empty pattern")
	}
	var err error
	if r.Action, err = ParseAction(field(colAction)); err != nil {
		return Rule{}, err
	}
	if r.Match, err = ParseMatchMode(field(colMatch)); err != nil {
		return Rule{}, err
	}
	if s := field(colSeverity); s != "" {
		n, err := strconv.ParseUint(s, 10, 8)
		if err != nil || Severity(n) > MaxSeverity {
			return Rule{}, fmt.Errorf("invalid severity %q: want 0..%d", s, MaxSeverity)
		}
		r.Severity = Severity(n)
	}
	return r, nil
}

// WriteCSV writes rules in the format read by ParseCSV, with a header row.
// A zero severity is written as an empty field.
func WriteCSV(w io.Writer, rules []Rule) error {
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	if err := cw.Write(writeColumns); err != nil {
		return err
	}
	for _, r := range rules {
		sev := ""
		if r.Severity != 0 {
			sev = strconv.Itoa(int(r.Severity))
		}
		rec := []string{
			r.Pattern, r.Action.String(), r.Match.String(), r.Category, r.Locale,
			r.Source, r.SourceURL, r.Attribution, sev,
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
