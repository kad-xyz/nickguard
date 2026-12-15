// Command enpack builds the rule files of the English pack from the word
// lists of three MIT-licensed libraries, each pinned to a fixed commit:
//
//	go run ./tools/enpack \
//		-gosh-darnit DIR -go-profanity-out DIR -go-away DIR [-out lang/en/data]
//
// Each DIR is a git clone of the library checked out at the pinned commit.
// The lists are read with go/parser, so no library code is run.
//
// Markup:
//   - gosh-darnit is the base: the category comes from the section comment
//     of the word group, the severity from the group, the action is REVIEW
//     for mild words and BLOCK otherwise, the match mode is TOKEN;
//   - go-profanity-out: "*word*" is CONTAINS, anything else TOKEN;
//   - go-away: profanities are TOKEN, false negatives BLOCK TOKEN;
//   - the false positive lists of both become ALLOW CONTAINS, since they are
//     substrings ("lass" for "class"); an entry is kept only if it is at
//     least minAllow letters long, differs from every bad word and contains
//     at least one deciding pattern, which is what it can switch off;
//   - words found only in the last two libraries take their category and
//     severity from the extra table below;
//   - the review table turns ordinary words that the libraries rate above
//     mild into REVIEW; the drop table removes names of people, brands and
//     titles; the promote table (built by a mechanical rule) and the
//     promoteManual table (by decision) turn BLOCK words from TOKEN into
//     CONTAINS;
//   - spaces and hyphens are removed from words; a word that is not made of
//     ASCII letters and digits after that is rejected and reported;
//   - rules with the same pattern and match mode are merged, in the order
//     gosh-darnit, go-profanity-out, go-away (the first one wins).
//
// Dropped and rejected entries are reported on standard error. The command
// fails if a table entry names a word that the lists do not have.
//
// The output is sorted, so a second run gives identical files. The command
// writes only the files listed in outputFiles; hand-maintained rules live in
// manual.csv next to them and are never touched.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kad-xyz/nickguard/rule"
)

// locale is the locale of every generated rule.
const locale = "en"

// source describes one library.
type source struct {
	name        string // value of the source column
	repo        string // repository URL
	commit      string // pinned commit
	attribution string // value of the attribution column
}

// url links a file of the library at the pinned commit.
func (s source) url(file string) string {
	return s.repo + "/blob/" + s.commit + "/" + file
}

var (
	goshDarnit = source{
		name:        "GOSH_DARNIT",
		repo:        "https://github.com/geoherna/gosh-darnit",
		commit:      "6187e30d6dacb578a50d33a48a751f4672f615e0",
		attribution: "Copyright (c) 2024 geoherna, MIT License",
	}
	profanityOut = source{
		name:        "PROFANITY_OUT",
		repo:        "https://github.com/tiendc/go-profanity-out",
		commit:      "a9883819c1635f4a572eff1625fc65c0ef6df849",
		attribution: "Copyright (c) 2025 tiendc, MIT License",
	}
	goAway = source{
		name:        "GO_AWAY",
		repo:        "https://github.com/TwiN/go-away",
		commit:      "33ab2b093c9d398c57a74864cf5c75608771777f",
		attribution: "Copyright (c) 2022-2023 TwiN, MIT License",
	}
)

// sections maps the section comments of gosh-darnit's wordGroups, by
// prefix, to categories.
var sections = []struct{ prefix, category string }{
	{"General profanity", "profanity"},
	{"Compound", "profanity"},
	{"Sexual terms", "sexual"},
	{"Anatomical", "sexual"},
	{"Racial slurs", "hate_ethnic"},
	{"Homophobic", "hate_lgbt"},
	{"Transphobic", "hate_lgbt"},
	{"Ableist", "hate_disability"},
	{"Body-shaming", "abuse"},
}

// severities maps gosh-darnit's severity constants.
var severities = map[string]rule.Severity{
	"SeverityMild":     1,
	"SeverityModerate": 2,
	"SeveritySevere":   3,
}

// markup is the category and severity of a word.
type markup struct {
	category string
	severity rule.Severity
}

// extra marks up the words that go-profanity-out and go-away list and
// gosh-darnit does not, keyed by pattern. Severity follows gosh-darnit's
// scale: 1 mild, 2 moderate, 3 severe.
var extra = map[string]markup{
	"biatch":    {"profanity", 3},
	"bollok":    {"profanity", 1},
	"btch":      {"profanity", 3},
	"butt":      {"profanity", 1},
	"choad":     {"sexual", 2},
	"feck":      {"profanity", 1},
	"fellate":   {"sexual", 2},
	"flange":    {"sexual", 1},
	"gyat":      {"sexual", 1},
	"hoe":       {"profanity", 1},
	"incest":    {"sexual", 1},
	"jerk":      {"abuse", 1},
	"masturbat": {"sexual", 2},
	"muff":      {"sexual", 1},
	"naked":     {"sexual", 1},
	"nazi":      {"extremism", 3},
	"niggu":     {"hate_ethnic", 3},
	"nipple":    {"sexual", 1},
	"nips":      {"sexual", 1},
	"nude":      {"sexual", 1},
	"pedophile": {"child_abuse", 3},
	"poop":      {"profanity", 1},
	"prick":     {"profanity", 1},
	"prostitut": {"sexual", 1},
	"pussie":    {"sexual", 2},
	"rape":      {"sexual", 3},
	"rapist":    {"sexual", 3},
	"sex":       {"sexual", 1},
	"sexy":      {"sexual", 1},
	"shiter":    {"profanity", 2},
	"spunk":     {"sexual", 1},
	"suckmy":    {"sexual", 2},
	"tittie":    {"sexual", 2},
	"turd":      {"profanity", 1},
}

// review lists words that the libraries rate moderate or severe but that
// are ordinary words, names or self-descriptions far more often than
// insults; their rules become REVIEW.
var review = map[string]string{
	"negro":     "Spanish and Portuguese for black; the Negro Leagues",
	"negroes":   "plural of negro",
	"jap":       "abbreviation of Japan and Japanese",
	"japs":      "plural of jap",
	"homo":      "Latin for human; homo sapiens",
	"homos":     "plural of homo",
	"lesbos":    "the Greek island",
	"queer":     "reclaimed self-description; odd",
	"queers":    "plural of queer",
	"sodomite":  "scripture",
	"sodomites": "plural of sodomite",
	"bj":        "initials",
	"dick":      "first name (Richard)",
	"tit":       "the bird; tit for tat",
	"hooker":    "surname; rugby position",
	"pimp":      "pimp my ride: to decorate",
	"midget":    "small car and racing classes",
	"gringo":    "neutral word for a foreigner in Latin America",
}

// drop lists words that are names of real people, brands or titles rather
// than profanity or its false positives; they are left out.
var drop = map[string]string{
	"dickvandyke": "a person's name (white list)",
	"tysongay":    "a person's name (white list)",
	"arsenal":     "a football club (white list)",
	"redskins":    "a former team name",
	"muppet":      "a brand",
	"muppets":     "a brand",
	"gimp":        "a software title",
	"sambo":       "a martial art",
}

// promote lists BLOCK words whose TOKEN rule becomes CONTAINS, so that they
// are caught inside longer strings ("xmotherfuckerx"). Precision comes
// first: a word stays here only if TestPromoteTable accepts it, with no
// exceptions made by hand:
//   - its folded pattern is at least 6 letters long;
//   - the junction check does not flag it: the word does not lie inside a
//     longer vocabulary word, and neither it nor it without its first or
//     last letter splits into x+y (two letters each at least) where x ends
//     and y begins a vocabulary word. A cut is ignored only when x is a
//     BLOCK pattern that ends no longer vocabulary word, or y one that
//     begins none. The vocabulary is /usr/share/dict/words (3 to 9
//     letters), /usr/share/dict/propernames when present and the words of
//     testdata/pass_*.txt, each with its -s, -es, -ing, -ed, -er, -ers forms;
//   - no clean corpus nickname is blocked by it (TestCorpus).
//
// TestPromoteTable checks both ways: every word here passes the rule, and
// every BLOCK word of the English pack that passes it is here. The table is
// exactly what the rule yields.
//
// Last run 2026-12-15 on macOS word lists over all BLOCK words of the pack:
// 12 words pass.
var promote = []string{
	"assfucker", "assfucking", "buttfucker", "buttfucking", "masturbation",
	"motherfucker", "motherfuckers", "motherfucking", "pornographic",
	"pornography", "sonofabitch", "sonuvabitch",
}

// promoteManual lists BLOCK words promoted from TOKEN to CONTAINS by
// decision, despite the mechanical rule of the promote table, which rejects
// them. It is kept by hand: every entry carries its reason and its known
// cost. TestPromoteTable checks that every entry is a BLOCK word of the pack
// and is not also in promote.
//
//   - fuck: glued into nicknames far more often than any other word
//     ("fuckyou", "xXfuckXx", "fu_ck"). The mechanical rule rejects it: it is
//     4 letters long, and the junction check cuts it as fu|ck ("tofu" +
//     words starting with "ck"). Known cost, measured on 2026-12-15: no new
//     hit among the words of /usr/share/dict/words, none in the clean
//     corpora; newly blocked are names that hold f-u-c-k ("Fuckel") and
//     junctions of a word ending in "f" or "fu" with one starting with "uck"
//     or "ck" ("ChefUckermark", "WolfUckfield", "KungFuCkid"), also across
//     separators ("Chef_Uckermark", "snafu.ck") and with a doubled "f"
//     collapsed ("StuffUcker"). An ALLOW rule cannot help there: it would have to cover
//     the whole word.
var promoteManual = []string{"fuck"}

// promoted returns the words of both promote tables.
func promoted() []string {
	return append(slices.Clone(promote), promoteManual...)
}

// tables are the hand-made parts of the markup.
type tables struct {
	extra   map[string]markup
	review  map[string]string
	drop    map[string]string
	promote []string
}

// minAllow is the minimum length, in letters, of an ALLOW rule.
const minAllow = 4

// allowCategory is the category of ALLOW rules: the false positive lists
// guard against profanity matches.
const allowCategory = "profanity"

// outputFiles are the files the command owns.
var outputFiles = []string{"allow.csv", "hate.csv", "profanity.csv", "sexual.csv"}

// fileFor names the output file of a rule.
func fileFor(r rule.Rule) string {
	switch {
	case r.Action == rule.Allow:
		return "allow.csv"
	case strings.HasPrefix(r.Category, "hate_") || r.Category == "extremism":
		return "hate.csv"
	case r.Category == "sexual" || r.Category == "child_abuse":
		return "sexual.csv"
	default:
		return "profanity.csv"
	}
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "enpack:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fl := flag.NewFlagSet("enpack", flag.ContinueOnError)
	goshDir := fl.String("gosh-darnit", "", "clone of github.com/geoherna/gosh-darnit")
	profanityDir := fl.String("go-profanity-out", "", "clone of github.com/tiendc/go-profanity-out")
	awayDir := fl.String("go-away", "", "clone of github.com/TwiN/go-away")
	out := fl.String("out", filepath.Join("lang", "en", "data"), "output directory")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if *goshDir == "" || *profanityDir == "" || *awayDir == "" || fl.NArg() > 0 {
		return errors.New("usage: enpack -gosh-darnit DIR -go-profanity-out DIR -go-away DIR [-out DIR]")
	}
	for _, c := range []struct {
		dir string
		src source
	}{{*goshDir, goshDarnit}, {*profanityDir, profanityOut}, {*awayDir, goAway}} {
		if err := checkCommit(c.dir, c.src.commit); err != nil {
			return err
		}
	}

	rules, dropped, err := build(*goshDir, *profanityDir, *awayDir, tables{extra, review, drop, promoted()})
	if err != nil {
		return err
	}
	if err := write(*out, rules); err != nil {
		return err
	}
	for _, d := range dropped {
		fmt.Fprintln(os.Stderr, "enpack: dropped", d)
	}
	fmt.Printf("enpack: %d rules written to %s\n", len(rules), *out)
	return nil
}

// checkCommit makes sure the clone in dir is checked out at commit.
func checkCommit(dir, commit string) error {
	b, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return fmt.Errorf("%s: git rev-parse: %w", dir, err)
	}
	if got := strings.TrimSpace(string(b)); got != commit {
		return fmt.Errorf("%s: checked out at %s, want %s", dir, got, commit)
	}
	return nil
}

// builder merges rules by key; the first rule with a key wins.
type builder struct {
	index map[rule.Key]int
	rules []rule.Rule
}

func (b *builder) has(r rule.Rule) bool {
	_, ok := b.index[r.Key()]
	return ok
}

// add keeps r unless a rule with its key is already there. A word listed
// twice by gosh-darnit keeps the higher severity.
func (b *builder) add(r rule.Rule) {
	if i, ok := b.index[r.Key()]; ok {
		old := b.rules[i]
		if old.Source == r.Source && r.Source == goshDarnit.name && r.Severity > old.Severity {
			b.rules[i] = r
		}
		return
	}
	b.index[r.Key()] = len(b.rules)
	b.rules = append(b.rules, r)
}

// build reads the three libraries and returns the merged, sorted rules and
// a sorted description of the entries it dropped or rejected.
func build(goshDir, profanityDir, awayDir string, tb tables) ([]rule.Rule, []string, error) {
	b := &builder{index: make(map[rule.Key]int)}
	var (
		errs     []error
		dropped  []string
		used     = make(map[string]bool) // extra entries
		usedDrop = make(map[string]bool)
	)
	// skip reports whether a cleaned rule is rejected or dropped by table.
	skip := func(r rule.Rule, err error) bool {
		var rej *rejectError
		switch {
		case errors.As(err, &rej):
			dropped = append(dropped, rej.Error())
			return true
		case err != nil:
			errs = append(errs, err)
			return true
		}
		if reason, ok := tb.drop[r.Pattern]; ok {
			usedDrop[r.Pattern] = true
			dropped = append(dropped, fmt.Sprintf("%s %q: %s", r.Source, r.Pattern, reason))
			return true
		}
		return false
	}

	// gosh-darnit.
	words, err := readGosh(filepath.Join(goshDir, "bad_words.go"))
	if err != nil {
		return nil, nil, err
	}
	for _, w := range words {
		r, err := newRule(w.word, goshDarnit, "bad_words.go")
		if skip(r, err) {
			continue
		}
		r.Category, r.Severity, r.Action = w.category, w.severity, actionFor(w.severity)
		b.add(r)
	}

	// Secondary lists, in priority order.
	type list struct {
		src   source
		dir   string
		file  string
		name  string
		allow bool // a false positive list
	}
	lists := []list{
		{profanityOut, profanityDir, "data/en/bad_words.go", "DefaultProfanities", false},
		{profanityOut, profanityDir, "data/en/bad_words.go", "DefaultFalsePositives", true},
		{goAway, awayDir, "profanities.go", "DefaultProfanities", false},
		{goAway, awayDir, "falsepositives.go", "DefaultFalsePositives", true},
		{goAway, awayDir, "falsenegatives.go", "DefaultFalseNegatives", false},
	}
	for _, l := range lists {
		words, err := readStrings(filepath.Join(l.dir, filepath.FromSlash(l.file)), l.name)
		if err != nil {
			return nil, nil, err
		}
		for _, w := range words {
			r, err := newRule(w, l.src, l.file)
			if skip(r, err) {
				continue
			}
			if l.allow {
				r.Action, r.Category, r.Match = rule.Allow, allowCategory, rule.Contains
				if utf8.RuneCountInString(r.Pattern) < minAllow {
					dropped = append(dropped, fmt.Sprintf("%s ALLOW %q: shorter than %d letters", l.src.name, r.Pattern, minAllow))
					continue
				}
			}
			if b.has(r) {
				continue
			}
			if l.allow {
				b.add(r)
				continue
			}
			m, ok := tb.extra[r.Pattern]
			if !ok {
				errs = append(errs, fmt.Errorf("%s %s: no markup for %q: add it to the extra table", l.src.name, l.name, r.Pattern))
				continue
			}
			used[r.Pattern] = true
			r.Category, r.Severity = m.category, m.severity
			r.Action = actionFor(m.severity)
			b.add(r)
		}
	}
	for w := range tb.extra {
		if !used[w] {
			errs = append(errs, fmt.Errorf("extra table: %q is not used, remove it", w))
		}
	}
	for w := range tb.drop {
		if !usedDrop[w] {
			errs = append(errs, fmt.Errorf("drop table: %q is not in the lists, remove it", w))
		}
	}
	usedReview := make(map[string]bool)
	for i := range b.rules {
		r := &b.rules[i]
		if _, ok := tb.review[r.Pattern]; ok && r.Action.Decides() {
			r.Action = rule.Review
			usedReview[r.Pattern] = true
		}
	}
	for w := range tb.review {
		if !usedReview[w] {
			errs = append(errs, fmt.Errorf("review table: %q is not a bad word of the lists, remove it", w))
		}
	}
	promoted := make(map[string]bool, len(tb.promote))
	for _, w := range tb.promote {
		promoted[w] = true
	}
	usedPromote := make(map[string]bool)
	for i := range b.rules {
		r := &b.rules[i]
		if !promoted[r.Pattern] || r.Match != rule.Token {
			continue
		}
		if r.Action != rule.Block {
			errs = append(errs, fmt.Errorf("promote table: %q is %s, not BLOCK", r.Pattern, r.Action))
		}
		if b.has(rule.Rule{Pattern: r.Pattern, Locale: r.Locale, Match: rule.Contains}) {
			errs = append(errs, fmt.Errorf("promote table: %q already has a CONTAINS rule", r.Pattern))
		}
		r.Match = rule.Contains
		usedPromote[r.Pattern] = true
	}
	for _, w := range tb.promote {
		if !usedPromote[w] {
			errs = append(errs, fmt.Errorf("promote table: %q is not a TOKEN bad word of the lists, remove it", w))
		}
	}
	if len(errs) > 0 {
		sortErrors(errs)
		return nil, nil, errors.Join(errs...)
	}

	// An ALLOW rule equal to a bad word would switch that word off
	// entirely; one that contains no deciding pattern switches nothing off.
	var deciding []string
	bad := make(map[string]bool)
	for _, r := range b.rules {
		if r.Action.Decides() {
			deciding = append(deciding, r.Pattern)
			bad[r.Pattern] = true
		}
	}
	rules := make([]rule.Rule, 0, len(b.rules))
	for _, r := range b.rules {
		if r.Action == rule.Allow {
			if bad[r.Pattern] {
				dropped = append(dropped, fmt.Sprintf("%s ALLOW %q: equal to a bad word", r.Source, r.Pattern))
				continue
			}
			if !coversAny(r.Pattern, deciding) {
				dropped = append(dropped, fmt.Sprintf("%s ALLOW %q: contains no bad word", r.Source, r.Pattern))
				continue
			}
		}
		rules = append(rules, r)
	}
	sortRules(rules)
	sort.Strings(dropped)
	return rules, dropped, nil
}

// coversAny reports whether some pattern of bad is a substring of allow.
func coversAny(allow string, bad []string) bool {
	for _, p := range bad {
		if strings.Contains(allow, p) {
			return true
		}
	}
	return false
}

// sortRules puts rules in the output order: category, pattern, match mode.
func sortRules(rules []rule.Rule) {
	sort.Slice(rules, func(i, j int) bool {
		a, c := rules[i], rules[j]
		if a.Category != c.Category {
			return a.Category < c.Category
		}
		if a.Pattern != c.Pattern {
			return a.Pattern < c.Pattern
		}
		return a.Match < c.Match
	})
}

// sortErrors orders errors by text, so that the report is stable.
func sortErrors(errs []error) {
	sort.Slice(errs, func(i, j int) bool { return errs[i].Error() < errs[j].Error() })
}

// actionFor maps a severity to an action: mild words go to review.
func actionFor(s rule.Severity) rule.Action {
	if s == 1 {
		return rule.Review
	}
	return rule.Block
}

// rejectError reports a listed word that is not made of ASCII letters and
// digits; such words are left out, not treated as a failure.
type rejectError struct {
	source, word string
}

func (e *rejectError) Error() string {
	return fmt.Sprintf("%s %q: not ASCII letters and digits", e.source, e.word)
}

// newRule builds a rule skeleton from a listed word: "*word*" is CONTAINS,
// anything else TOKEN; the pattern is lower-cased without spaces and
// hyphens. A pattern with anything but ASCII letters and digits yields a
// *rejectError.
func newRule(word string, src source, file string) (rule.Rule, error) {
	w := strings.TrimSpace(word)
	match := rule.Token
	lead, trail := strings.HasPrefix(w, "*"), len(w) > 1 && strings.HasSuffix(w, "*")
	switch {
	case lead && trail:
		match = rule.Contains
		w = w[1 : len(w)-1]
	case lead || trail:
		return rule.Rule{}, fmt.Errorf("%s %s: %q: only *word* is supported", src.name, file, word)
	}
	p := strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return unicode.ToLower(r)
	}, w)
	if p == "" {
		return rule.Rule{}, fmt.Errorf("%s %s: empty word %q", src.name, file, word)
	}
	for _, r := range p {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return rule.Rule{}, &rejectError{source: src.name, word: word}
		}
	}
	return rule.Rule{
		Pattern:     p,
		Match:       match,
		Locale:      locale,
		Source:      src.name,
		SourceURL:   src.url(file),
		Attribution: src.attribution,
	}, nil
}

// goshWord is a word of gosh-darnit with its markup.
type goshWord struct {
	word     string
	category string
	severity rule.Severity
}

// readGosh reads gosh-darnit's wordGroups. Each group is
// {Severity, []string{...}}; the category comes from the last comment
// between the previous group and this one, or carries over from the
// previous group.
func readGosh(path string) ([]goshWord, error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	expr, err := findVar(f, "wordGroups")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return nil, fmt.Errorf("%s: wordGroups is not a composite literal", path)
	}

	var (
		words    []goshWord
		category string
		prev     = lit.Lbrace
	)
	for i, elt := range lit.Elts {
		if text := commentBetween(f.Comments, prev, elt.Pos()); text != "" {
			category = ""
			for _, s := range sections {
				if strings.HasPrefix(text, s.prefix) {
					category = s.category
					break
				}
			}
			if category == "" {
				return nil, fmt.Errorf("%s: group %d: unknown section %q", path, i, text)
			}
		}
		if category == "" {
			return nil, fmt.Errorf("%s: group %d: no section comment", path, i)
		}
		prev = elt.End()

		group, ok := elt.(*ast.CompositeLit)
		if !ok || len(group.Elts) != 2 {
			return nil, fmt.Errorf("%s: group %d: want {Severity, []string{...}}", path, i)
		}
		id, ok := group.Elts[0].(*ast.Ident)
		if !ok {
			return nil, fmt.Errorf("%s: group %d: severity is not a constant", path, i)
		}
		sev, ok := severities[id.Name]
		if !ok {
			return nil, fmt.Errorf("%s: group %d: unknown severity %s", path, i, id.Name)
		}
		list, err := stringList(group.Elts[1])
		if err != nil {
			return nil, fmt.Errorf("%s: group %d: %w", path, i, err)
		}
		for _, w := range list {
			words = append(words, goshWord{word: w, category: category, severity: sev})
		}
	}
	return words, nil
}

// commentBetween returns the first line of the last comment group that
// lies entirely between from and to, or "".
func commentBetween(groups []*ast.CommentGroup, from, to token.Pos) string {
	text := ""
	for _, g := range groups {
		if g.Pos() > from && g.End() < to {
			text = g.Text()
		}
	}
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(first)
}

// readStrings reads a package-level []string variable.
func readStrings(path, name string) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return nil, err
	}
	expr, err := findVar(f, name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	list, err := stringList(expr)
	if err != nil {
		return nil, fmt.Errorf("%s: %s: %w", path, name, err)
	}
	return list, nil
}

// findVar returns the initial value of the package-level variable name.
func findVar(f *ast.File, name string) (ast.Expr, error) {
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, id := range vs.Names {
				if id.Name == name && i < len(vs.Values) {
					return vs.Values[i], nil
				}
			}
		}
	}
	return nil, fmt.Errorf("variable %s not found", name)
}

// stringList reads a []string{...} literal of string constants.
func stringList(expr ast.Expr) ([]string, error) {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return nil, errors.New("not a composite literal")
	}
	list := make([]string, 0, len(lit.Elts))
	for _, elt := range lit.Elts {
		bl, ok := elt.(*ast.BasicLit)
		if !ok || bl.Kind != token.STRING {
			return nil, errors.New("element is not a string literal")
		}
		s, err := strconv.Unquote(bl.Value)
		if err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	return list, nil
}

// write stores the rules in the output files the command owns. Every owned
// file is written, even when it gets no rules, so that stale rules vanish.
func write(dir string, rules []rule.Rule) error {
	byFile := make(map[string][]rule.Rule, len(outputFiles))
	for _, r := range rules {
		byFile[fileFor(r)] = append(byFile[fileFor(r)], r)
	}
	for name := range byFile {
		if !slices.Contains(outputFiles, name) {
			return fmt.Errorf("internal error: output file %s is not owned", name)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range outputFiles {
		var buf bytes.Buffer
		if err := rule.WriteCSV(&buf, byFile[name]); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
			return err
		}
	}
	return nil
}
