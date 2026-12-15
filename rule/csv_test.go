package rule

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseCSVBOMAndCRLF(t *testing.T) {
	in := "\xEF\xBB\xBFpattern;action;match;category;locale;source;source_url;attribution\r\n" +
		"балбес;BLOCK;TOKEN;abuse;ru;CURATED;;\r\n"
	got, err := ParseCSV(strings.NewReader(in))
	if err != nil {
		t.Fatalf("ParseCSV error: %v", err)
	}
	want := []Rule{{
		Pattern:  "балбес",
		Action:   Block,
		Match:    Token,
		Category: "abuse",
		Locale:   "ru",
		Source:   "CURATED",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseCSV = %+v, want %+v", got, want)
	}
}

// Columns are found by name in any order. Notes go into columns whose name
// starts with "x_"; an unknown column without the prefix is ignored too for
// now, though such names are reserved for the format.
func TestParseCSVColumnOrderAndUnknownColumn(t *testing.T) {
	in := "x_note;note;locale;match;pattern;action;category\n" +
		"why;whatever;en;PREFIX;  Shit ;review;profanity\n"
	got, err := ParseCSV(strings.NewReader(in))
	if err != nil {
		t.Fatalf("ParseCSV error: %v", err)
	}
	want := []Rule{{
		Pattern:  "shit",
		Action:   Review,
		Match:    Prefix,
		Category: "profanity",
		Locale:   "en",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseCSV = %+v, want %+v", got, want)
	}
}

func TestParseCSVSeverity(t *testing.T) {
	in := "pattern;action;match;severity\n" +
		"a;BLOCK;TOKEN;3\n" +
		"b;BLOCK;TOKEN;\n"
	got, err := ParseCSV(strings.NewReader(in))
	if err != nil {
		t.Fatalf("ParseCSV error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d rules, want 2", len(got))
	}
	if got[0].Severity != Severity(3) {
		t.Errorf("Severity = %d, want 3", got[0].Severity)
	}
	if got[1].Severity != Severity(0) {
		t.Errorf("Severity = %d, want 0", got[1].Severity)
	}
}

func TestParseCSVSeverityOutOfRange(t *testing.T) {
	for _, sev := range []string{"4", "-1", "x"} {
		in := "pattern;action;match;severity\na;BLOCK;TOKEN;" + sev + "\n"
		_, err := ParseCSV(strings.NewReader(in))
		var pe *ParseError
		if !errors.As(err, &pe) {
			t.Fatalf("severity %q: error = %v, want *ParseError", sev, err)
		}
		if pe.Line != 2 {
			t.Errorf("severity %q: Line = %d, want 2", sev, pe.Line)
		}
	}
}

func TestParseCSVTrailingEmptyLineAndQuotedSeparator(t *testing.T) {
	in := "pattern;action;match;attribution\n" +
		"ass;BLOCK;TOKEN;\"Author; Co, 2020\"\n" +
		"\n"
	got, err := ParseCSV(strings.NewReader(in))
	if err != nil {
		t.Fatalf("ParseCSV error: %v", err)
	}
	want := []Rule{{Pattern: "ass", Action: Block, Match: Token, Attribution: "Author; Co, 2020"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseCSV = %+v, want %+v", got, want)
	}
}

func TestParseCSVMissingPatternColumn(t *testing.T) {
	in := "action;match\nBLOCK;TOKEN\n"
	_, err := ParseCSV(strings.NewReader(in))
	if err == nil {
		t.Fatal("want error")
	}
	var pe *ParseError
	if !errors.As(err, &pe) {
		t.Fatalf("error = %v, want *ParseError", err)
	}
	if pe.Line != 0 {
		t.Errorf("Line = %d, want 0", pe.Line)
	}
	if strings.Contains(err.Error(), "line") {
		t.Errorf("error %q should not mention a line", err.Error())
	}
}

func TestParseCSVEmptyInput(t *testing.T) {
	if _, err := ParseCSV(strings.NewReader("")); err == nil {
		t.Fatal("want error for missing header")
	}
}

func TestParseCSVBadActionLine(t *testing.T) {
	in := "pattern;action;match\n" +
		"ok;BLOCK;TOKEN\n" +
		"bad;NOPE;TOKEN\n"
	_, err := ParseCSV(strings.NewReader(in))
	var pe *ParseError
	if !errors.As(err, &pe) {
		t.Fatalf("error = %v, want *ParseError", err)
	}
	if pe.Line != 3 {
		t.Errorf("Line = %d, want 3", pe.Line)
	}
	if !strings.Contains(err.Error(), "line 3") {
		t.Errorf("error %q should mention line 3", err.Error())
	}
}

func TestParseCSVTwoBadLines(t *testing.T) {
	in := "pattern;action;match\n" +
		"a;NOPE;TOKEN\n" +
		"b;BLOCK;TOKEN\n" +
		"c;BLOCK;WRONG\n"
	_, err := ParseCSV(strings.NewReader(in))
	if err == nil {
		t.Fatal("want error")
	}
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		t.Fatalf("error %T is not a joined error", err)
	}
	errs := joined.Unwrap()
	if len(errs) != 2 {
		t.Fatalf("got %d errors, want 2: %v", len(errs), err)
	}
	wantLines := []int{2, 4}
	for i, e := range errs {
		var pe *ParseError
		if !errors.As(e, &pe) {
			t.Fatalf("error %d = %v, want *ParseError", i, e)
		}
		if pe.Line != wantLines[i] {
			t.Errorf("error %d Line = %d, want %d", i, pe.Line, wantLines[i])
		}
	}
}

func TestParseCSVEmptyPattern(t *testing.T) {
	in := "pattern;action;match\n  ;BLOCK;TOKEN\n"
	_, err := ParseCSV(strings.NewReader(in))
	var pe *ParseError
	if !errors.As(err, &pe) || pe.Line != 2 {
		t.Fatalf("error = %v, want *ParseError at line 2", err)
	}
}

func TestWriteCSVRoundTrip(t *testing.T) {
	rules := []Rule{
		{Pattern: "балбес", Action: Block, Match: Token, Category: "abuse", Locale: "ru", Source: "CURATED"},
		{
			Pattern: "shit", Action: Review, Match: Prefix, Category: "profanity", Locale: "en",
			Severity: 2, Source: "list", SourceURL: "https://example.com/a;b", Attribution: "Author \"Q\"; 2020",
		},
		{Pattern: "admin", Action: Reserved, Match: Exact, Severity: 3},
		{Pattern: "hole", Action: Allow, Match: Suffix},
		{Pattern: "x", Action: Off, Match: Contains},
		{Pattern: "y", Action: Candidate, Match: Token, Severity: 1},
	}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, rules); err != nil {
		t.Fatalf("WriteCSV error: %v", err)
	}
	got, err := ParseCSV(&buf)
	if err != nil {
		t.Fatalf("ParseCSV error: %v", err)
	}
	if !reflect.DeepEqual(got, rules) {
		t.Errorf("round trip mismatch:\n got %+v\nwant %+v", got, rules)
	}
}

func TestParseErrorMessage(t *testing.T) {
	if got := (&ParseError{Line: 5, Msg: "bad"}).Error(); got != "line 5: bad" {
		t.Errorf("Error() = %q", got)
	}
	if got := (&ParseError{Msg: "bad"}).Error(); got != "bad" {
		t.Errorf("Error() = %q", got)
	}
}
