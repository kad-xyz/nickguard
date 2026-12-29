package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/ru"
	"github.com/kad-xyz/nickguard/rule"
)

const header = "pattern;action;match;category;locale\n"

// call runs the tool and returns the exit code, stdout and stderr.
func call(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

// writeFile writes a file into a temporary directory and returns its path.
func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// lines splits output into non-empty lines.
func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func TestCheckBlock(t *testing.T) {
	code, out, errOut := call(t, "", "check", "хуй")
	if code != 1 {
		t.Fatalf("code = %d, want 1; stderr: %s", code, errOut)
	}
	if !strings.Contains(out, "BLOCK") || !strings.Contains(out, "profanity") {
		t.Errorf("output %q lacks BLOCK and profanity", out)
	}
	if len(lines(out)) != 1 {
		t.Errorf("want one line, got %q", out)
	}
}

func TestCheckJSON(t *testing.T) {
	code, out, errOut := call(t, "", "check", "--json", "Вася")
	if code != 0 {
		t.Fatalf("code = %d, want 0; stderr: %s", code, errOut)
	}
	if !strings.Contains(out, `"action":"NONE"`) {
		t.Errorf("output %q lacks \"action\":\"NONE\"", out)
	}
	var d jsonDecision
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if d.Nick != "Вася" || d.Action != "NONE" || d.Findings == nil {
		t.Errorf("decision = %+v", d)
	}
}

func TestCheckJSONBlock(t *testing.T) {
	code, out, _ := call(t, "", "check", "хуй", "--json")
	if code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	var d jsonDecision
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if d.Action != "BLOCK" || len(d.Findings) == 0 {
		t.Fatalf("decision = %+v", d)
	}
	f := d.Findings[0]
	if f.Code != "rule.match" || f.Category != "profanity" || f.Pattern == "" || f.Match == "" {
		t.Errorf("finding = %+v", f)
	}
}

func TestCheckStdin(t *testing.T) {
	code, out, _ := call(t, "Вася\r\n\nхуй\n", "check", "--no-form")
	if code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	got := lines(out)
	if len(got) != 2 || !strings.HasPrefix(got[0], "Вася\tNONE") || !strings.HasPrefix(got[1], "хуй\tBLOCK") {
		t.Errorf("output = %q", out)
	}
}

func TestCheckEmptyInput(t *testing.T) {
	code, out, _ := call(t, "", "check")
	if code != 0 || out != "" {
		t.Errorf("code = %d, output %q; want 0 and nothing", code, out)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"check"}, nil, &stdout, &stderr); code != 0 {
		t.Errorf("nil stdin: code = %d", code)
	}
}

func TestCheckFormFinding(t *testing.T) {
	code, out, _ := call(t, "", "check", "ab")
	if code != 1 || !strings.Contains(out, "form.") {
		t.Errorf("code = %d, output %q; want a form finding", code, out)
	}
	code, out, _ = call(t, "", "check", "--no-form", "ab")
	if code != 0 || !strings.Contains(out, "NONE") {
		t.Errorf("--no-form: code = %d, output %q", code, out)
	}
}

func TestCheckRules(t *testing.T) {
	p := writeFile(t, "rules.csv", header+"вася;BLOCK;TOKEN;custom;ru\n")
	code, out, errOut := call(t, "", "check", "--rules", p, "Вася")
	if code != 1 {
		t.Fatalf("code = %d, want 1; stderr: %s", code, errOut)
	}
	if !strings.Contains(out, "BLOCK") || !strings.Contains(out, "custom") || !strings.Contains(out, `"вася"`) {
		t.Errorf("output = %q", out)
	}
}

func TestCheckCategories(t *testing.T) {
	code, out, _ := call(t, "", "check", "--categories", "politics_*", "--no-form", "хуй")
	if code != 0 || !strings.Contains(out, "NONE") {
		t.Errorf("code = %d, output %q; profanity must be off", code, out)
	}
}

func TestCheckErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.csv")
	bad := writeFile(t, "bad.csv", header+"x;NOPE;TOKEN;c;ru\n")
	for _, args := range [][]string{
		{"check", "--packs", "de", "x"},
		{"check", "--packs", "", "x"},
		{"check", "--frob", "x"},
		{"check", "--rules", missing, "x"},
		{"check", "--rules", bad, "x"},
		{"check", "--categories", "a*b", "x"},
		{"check", "--categories", ",", "x"},
	} {
		code, out, errOut := call(t, "", args...)
		if code != 2 || out != "" || errOut == "" {
			t.Errorf("%q: code = %d, stdout %q, stderr %q; want 2, nothing, a message", args, code, out, errOut)
		}
	}
}

func TestCheckDashDash(t *testing.T) {
	code, out, _ := call(t, "", "check", "--no-form", "--", "-x-", "--json")
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	got := lines(out)
	if len(got) != 2 || !strings.HasPrefix(got[0], "-x-\t") || !strings.HasPrefix(got[1], "--json\t") {
		t.Errorf("output = %q", out)
	}
}

func TestCheckOddNicknames(t *testing.T) {
	for _, nick := range []string{"", "\xff\xfe", "a\tb", strings.Repeat("ж", 5000), "\u200b"} {
		code, out, _ := call(t, "", "check", "--", nick)
		if code == 2 || len(lines(out)) != 1 {
			t.Errorf("%q: code = %d, output %q", nick, code, out)
		}
		code, out, _ = call(t, "", "check", "--json", "--", nick)
		if code == 2 || !json.Valid([]byte(out)) {
			t.Errorf("%q: code = %d, invalid JSON %q", nick, code, out)
		}
	}
}

func TestLint(t *testing.T) {
	p := writeFile(t, "rules.csv", header+
		"слово;BLOCK;TOKEN;profanity;ru\n"+
		"Плохо_Слово;BLOCK;TOKEN;profanity;ru\n"+
		"дурак;BADACTION;TOKEN;abuse;ru\n"+
		"слово;REVIEW;TOKEN;profanity;ru\n")
	code, out, errOut := call(t, "", "lint", p)
	if code != 1 {
		t.Fatalf("code = %d, want 1; stderr: %s", code, errOut)
	}
	got := lines(out)
	if len(got) != 3 {
		t.Fatalf("want 3 issues, got %q", got)
	}
	for i, want := range []struct{ prefix, text string }{
		{p + ":3: ", "Плохо_Слово"},
		{p + ":4: ", "BADACTION"},
		{p + ":5: ", "duplicate of line 2"},
	} {
		if !strings.HasPrefix(got[i], want.prefix) || !strings.Contains(got[i], want.text) {
			t.Errorf("issue %d = %q, want prefix %q and %q", i, got[i], want.prefix, want.text)
		}
	}
}

func TestLintClean(t *testing.T) {
	p := writeFile(t, "rules.csv", "\xEF\xBB\xBF"+header+
		"слово;BLOCK;TOKEN;profanity;ru\n"+
		"вася;REVIEW;EXACT;impersonation;ru\n"+
		"shit;BLOCK;CONTAINS;profanity;en\n"+
		"канал;ALLOW;TOKEN;;ru\n"+
		"анал;OFF;TOKEN;sexual;ru\n")
	code, out, errOut := call(t, "", "lint", p)
	if code != 0 || out != "" {
		t.Errorf("code = %d, output %q, stderr %q; want a clean file", code, out, errOut)
	}
}

// A number code is a rule like any other: lint accepts it in the num view
// of the Russian pack, and an OFF row with its key is valid.
func TestLintNumberCodes(t *testing.T) {
	p := writeFile(t, "rules.csv", header+
		"322;BLOCK;TOKEN;drugs;ru\n"+
		"1488;BLOCK;TOKEN;hate_ethnic;ru\n"+
		"228;OFF;TOKEN;;ru\n")
	code, out, errOut := call(t, "", "lint", "--packs", "ru", p)
	if code != 0 || out != "" {
		t.Errorf("code = %d, output %q, stderr %q; want a clean file", code, out, errOut)
	}
}

// Without a view of numbers a number code enters no view: lint reports it,
// and check prints the warning.
func TestNumberCodeWithoutView(t *testing.T) {
	p := writeFile(t, "rules.csv", header+"8008;BLOCK;TOKEN;sexual;en\n")
	code, out, _ := call(t, "", "lint", "--packs", "en", p)
	if code != 1 || !strings.Contains(out, "number code enters no view") {
		t.Errorf("lint: code = %d, output %q; want the number code reported", code, out)
	}
	_, _, errOut := call(t, "", "check", "--packs", "en", "--rules", p, "boob")
	if !strings.Contains(errOut, "number code enters no view") {
		t.Errorf("check: stderr %q; want the warning", errOut)
	}
}

func TestLintChecks(t *testing.T) {
	p := writeFile(t, "rules.csv", header+
		"хуй;BLOCK;CONTAINS;profanity;ru\n"+ // 2
		"хуйло;BLOCK;TOKEN;profanity;ru\n"+ // 3: covered by line 2
		"хуйня;REVIEW;TOKEN;profanity;ru\n"+ // 4: other action, not covered
		"ж;BLOCK;PREFIX;profanity;ru\n"+ // 5: a single rune
		"wort;BLOCK;TOKEN;profanity;de\n"+ // 6: unknown locale
		"___;BLOCK;TOKEN;profanity;ru\n") // 7: folds to nothing
	code, out, _ := call(t, "", "lint", p)
	if code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	for _, want := range []struct{ prefix, text string }{
		{p + ":3: ", "covered by rule"},
		{p + ":5: ", "single rune"},
		{p + ":6: ", `"de"`},
		{p + ":7: ", "folds to nothing"},
	} {
		found := false
		for _, l := range lines(out) {
			if strings.HasPrefix(l, want.prefix) && strings.Contains(l, want.text) {
				found = true
			}
		}
		if !found {
			t.Errorf("no issue %q %q in\n%s", want.prefix, want.text, out)
		}
	}
	for _, l := range lines(out) {
		if strings.HasPrefix(l, p+":2: ") || strings.HasPrefix(l, p+":4: ") {
			t.Errorf("unexpected issue %q", l)
		}
	}
}

// TOKEN does not cover EXACT with the same pattern: EXACT ignores the
// separator in "pr_omo", which TOKEN crosses only letter by letter.
func TestLintTokenDoesNotCoverExact(t *testing.T) {
	const token, exact = "promo;BLOCK;TOKEN;custom;en\n", "promo;BLOCK;EXACT;custom;en\n"
	both := writeFile(t, "rules.csv", header+token+exact)
	code, out, errOut := call(t, "", "lint", "--packs", "en", both)
	if code != 0 || out != "" {
		t.Errorf("lint: code = %d, output %q, stderr %q; want a clean file", code, out, errOut)
	}

	// The EXACT rule is not redundant: without it the decision changes.
	alone := writeFile(t, "token.csv", header+token)
	for _, c := range []struct {
		path string
		code int
	}{{both, 1}, {alone, 0}} {
		if code, out, _ := call(t, "", "check", "--packs", "en", "--rules", c.path, "pr_omo"); code != c.code {
			t.Errorf("check with %s: code = %d, output %q; want code %d", filepath.Base(c.path), code, out, c.code)
		}
	}
}

func TestLintBadFiles(t *testing.T) {
	for name, content := range map[string]string{
		"invalid-utf8": header + "\xff\xfe;BLOCK;TOKEN;x;ru\nок\xc0;BLOCK;CONTAINS;x;ru\n",
		"no-header":    "",
		"no-columns":   "foo;bar\nx;y\n",
		"bad-quote":    header + "\"x;BLOCK;TOKEN;c;ru\n",
		"short-row":    header + "x\n",
	} {
		p := writeFile(t, name+".csv", content)
		code, out, _ := call(t, "", "lint", p)
		if code != 1 || out == "" {
			t.Errorf("%s: code = %d, output %q; want issues", name, code, out)
		}
	}
}

func TestLintErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.csv")
	for _, args := range [][]string{
		{"lint"},
		{"lint", missing},
		{"lint", "--packs", "de", missing},
	} {
		code, out, errOut := call(t, "", args...)
		if code != 2 || out != "" || errOut == "" {
			t.Errorf("%q: code = %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

// barePacks returns the Russian pack without its built-in rules plus the
// given ones, so that pack data cannot change the results.
func barePacks(rules ...rule.Rule) []nickguard.Pack {
	p := ru.Pack(ru.WithoutRules())
	p.Rules = rules
	return []nickguard.Pack{p}
}

// fileRules parses rule file content.
func fileRules(t *testing.T, content string) []rule.Rule {
	t.Helper()
	rs, err := rule.ParseCSV(strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func TestDryrun(t *testing.T) {
	rules := fileRules(t, header+"анал;BLOCK;CONTAINS;sexual;ru\n")
	var warns warningLog
	rep, err := measure(barePacks(), "test", rules, []string{"канал", "анальгин", "Вася"}, &warns)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	writeDryrunText(&out, rep, 20)
	for _, want := range []string{"nicknames: 3", "hit by the rules: 2", "канал", "анальгин"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "Вася") {
		t.Errorf("output names a nickname without hits:\n%s", out.String())
	}

	out.Reset()
	writeDryrunJSON(&out, rep, 20)
	var got jsonDryrun
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON %q: %v", out.String(), err)
	}
	if got.Nicks != 3 || got.Hit != 2 || len(got.Rules) != 1 || got.Rules[0].Hits != 2 ||
		strings.Join(got.Rules[0].Examples, ",") != "канал,анальгин" {
		t.Errorf("report = %+v", got)
	}
}

func TestDryrunOrderAndPackRules(t *testing.T) {
	rules := fileRules(t, header+
		"вас;REVIEW;PREFIX;custom;ru\n"+
		"анал;CANDIDATE;CONTAINS;sexual;ru\n"+
		"никогда;BLOCK;TOKEN;custom;ru\n")
	// "хуй" is hit by a pack rule only and must not be counted.
	packs := barePacks(rule.Rule{Pattern: "хуй", Action: rule.Block, Match: rule.Token, Category: "profanity", Locale: "ru"})
	var warns warningLog
	rep, err := measure(packs, "test", rules, []string{"канал", "анальгин", "анализ", "Вася", "хуй"}, &warns)
	if err != nil {
		t.Fatal(err)
	}
	if rep.nicks != 5 || rep.hit != 4 || rep.quiet != 1 || len(rep.rules) != 2 {
		t.Fatalf("report = %+v", rep)
	}
	if rep.rules[0].rule.Pattern != "анал" || rep.rules[0].rule.Action != rule.Candidate || rep.rules[0].hits != 3 ||
		rep.rules[1].rule.Pattern != "вас" || rep.rules[1].hits != 1 {
		t.Errorf("rules = %+v", rep.rules)
	}

	var out bytes.Buffer
	writeDryrunText(&out, rep, 1)
	if strings.Contains(out.String(), `"вас"`) || !strings.Contains(out.String(), "1 more") {
		t.Errorf("--top 1: output:\n%s", out.String())
	}
}

func TestDryrunCommand(t *testing.T) {
	rules := writeFile(t, "rules.csv", header+"вас;REVIEW;PREFIX;custom;ru\nникогда;BLOCK;TOKEN;custom;ru\n")
	nicks := writeFile(t, "nicks.txt", "Вася\nВасилий\nПетя\n")
	code, out, errOut := call(t, "", "dryrun", "--packs", "ru", "--rules", rules, "--nicks", nicks)
	if code != 0 {
		t.Fatalf("code = %d, want 0; stderr: %s", code, errOut)
	}
	for _, want := range []string{"nicknames: 3", "hit by the rules: 2", "without hits: 1", "Вася, Василий"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	code, out, _ = call(t, "", "dryrun", "--json", "--packs", "ru", "--rules", rules, "--nicks", nicks)
	if code != 0 {
		t.Fatalf("--json: code = %d", code)
	}
	var rep jsonDryrun
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if rep.Nicks != 3 || rep.Hit != 2 || rep.RulesQuiet != 1 || len(rep.Rules) != 1 || rep.Rules[0].Action != "REVIEW" {
		t.Errorf("report = %+v", rep)
	}
}

func TestDryrunEmptyNicks(t *testing.T) {
	rules := writeFile(t, "rules.csv", header+"анал;BLOCK;CONTAINS;sexual;ru\n")
	nicks := writeFile(t, "nicks.txt", "")
	code, out, _ := call(t, "", "dryrun", "--rules", rules, "--nicks", nicks)
	if code != 0 || !strings.Contains(out, "nicknames: 0") {
		t.Errorf("code = %d, output %q", code, out)
	}
}

func TestDryrunErrors(t *testing.T) {
	rules := writeFile(t, "rules.csv", header+"анал;BLOCK;CONTAINS;sexual;ru\n")
	nicks := writeFile(t, "nicks.txt", "канал\n")
	bad := writeFile(t, "bad.csv", header+"x;NOPE;TOKEN;c;ru\n")
	missing := filepath.Join(t.TempDir(), "missing")
	for _, args := range [][]string{
		{"dryrun"},
		{"dryrun", "--rules", rules},
		{"dryrun", "--nicks", nicks},
		{"dryrun", "--rules", rules, "--nicks", nicks, "extra"},
		{"dryrun", "--rules", rules, "--nicks", nicks, "--top", "-1"},
		{"dryrun", "--rules", missing, "--nicks", nicks},
		{"dryrun", "--rules", rules, "--nicks", missing},
		{"dryrun", "--rules", bad, "--nicks", nicks},
	} {
		code, out, errOut := call(t, "", args...)
		if code != 2 || out != "" || errOut == "" {
			t.Errorf("%q: code = %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	for _, args := range [][]string{nil, {"frob"}} {
		code, out, errOut := call(t, "", args...)
		if code != 2 || out != "" || !strings.Contains(errOut, "Usage:") {
			t.Errorf("%q: code = %d, stdout %q, stderr %q; want 2, nothing and the usage", args, code, out, errOut)
		}
	}
	code, out, _ := call(t, "", "help")
	if code != 0 || !strings.Contains(out, "Usage:") {
		t.Errorf("help: code = %d, output %q", code, out)
	}
}
