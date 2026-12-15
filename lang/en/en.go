// Package en is the English language pack: one view "lat" that folds
// lookalike letters, digits and symbols to Latin, the rule list merged from
// the gosh-darnit, go-profanity-out and go-away word lists, and the
// description of its categories.
//
// The generated rule files in data/ are produced by tools/enpack; hand
// additions go to data/manual.csv, which is loaded last and replaces
// generated rules with the same key. It holds the project's own allow rules
// and the reserved service and staff names (category impersonation, matched
// as the whole nickname).
package en

import (
	"bytes"
	"embed"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
	"sync"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// packName is the pack name and the locale of its rules.
const packName = "en"

// manualFile holds hand-maintained rules. It is never written by the
// generator and is loaded after the generated files.
const manualFile = "manual.csv"

//go:embed categories.csv data/*.csv
var files embed.FS

// Option configures Pack.
type Option func(*config)

type config struct {
	noRules bool
}

// WithoutRules returns the pack without its built-in rules: the language and
// the categories stay, so that only external rules are used.
func WithoutRules() Option {
	return func(c *config) { c.noRules = true }
}

// Pack returns the English pack. Every call returns a deep copy, so the
// caller may change the rules or the view tables before passing the pack to
// nickguard.WithPacks. Pack never panics: if the embedded data fails to
// parse, it returns what was parsed and Err reports the problem.
func Pack(opts ...Option) nickguard.Pack {
	var c config
	for _, o := range opts {
		if o != nil {
			o(&c)
		}
	}
	d := load()
	p := nickguard.Pack{
		Name:       packName,
		Language:   newLanguage(),
		Categories: slices.Clone(d.categories),
	}
	if !c.noRules {
		p.Rules = slices.Clone(d.rules)
	}
	return p
}

// Language returns a fresh copy of the language description of the pack.
func Language() *normalize.Language {
	return newLanguage()
}

// Err reports an error in the embedded data; it is nil for a correct build.
func Err() error {
	return load().err
}

// data is the parsed embedded data. It is built once and only read after.
type data struct {
	rules      []rule.Rule
	categories []nickguard.Category
	err        error
}

var (
	loadOnce sync.Once
	loaded   data
)

// load parses the embedded data on first use.
func load() *data {
	loadOnce.Do(func() {
		var errs []error
		cats, err := readCategories()
		if err != nil {
			errs = append(errs, err)
		}
		loaded.categories = cats
		rules, err := readRules()
		if err != nil {
			errs = append(errs, err)
		}
		loaded.rules = rules
		loaded.err = errors.Join(errs...)
	})
	return &loaded
}

// readRules parses every rule file: the generated ones in name order, then
// the manual one. A later rule with the same key replaces an earlier one in
// place. A file that fails to parse contributes no rules.
func readRules() ([]rule.Rule, error) {
	entries, err := fs.ReadDir(files, "data")
	if err != nil {
		return nil, fmt.Errorf("en: %w", err)
	}
	names := make([]string, 0, len(entries))
	hasManual := false
	for _, e := range entries {
		switch {
		case e.IsDir() || !strings.HasSuffix(e.Name(), ".csv"):
		case e.Name() == manualFile:
			hasManual = true
		default:
			names = append(names, e.Name())
		}
	}
	if hasManual {
		names = append(names, manualFile)
	}

	var (
		rules []rule.Rule
		index = make(map[rule.Key]int)
		errs  []error
	)
	for _, name := range names {
		b, err := files.ReadFile("data/" + name)
		if err != nil {
			errs = append(errs, fmt.Errorf("en: data/%s: %w", name, err))
			continue
		}
		parsed, err := rule.ParseCSV(bytes.NewReader(b))
		if err != nil {
			errs = append(errs, fmt.Errorf("en: data/%s: %w", name, err))
			continue
		}
		for _, r := range parsed {
			if i, ok := index[r.Key()]; ok {
				rules[i] = r
				continue
			}
			index[r.Key()] = len(rules)
			rules = append(rules, r)
		}
	}
	return rules, errors.Join(errs...)
}

// readCategories parses categories.csv: name;group;default;description. The
// default column is "on" or "off" (in any case): whether the category is
// checked when no category option names it.
func readCategories() ([]nickguard.Category, error) {
	const file = "categories.csv"
	b, err := files.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("en: %s: %w", file, err)
	}
	cr := csv.NewReader(bytes.NewReader(b))
	cr.Comma = ';'
	cr.FieldsPerRecord = 4

	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("en: %s: header: %w", file, err)
	}
	want := []string{"name", "group", "default", "description"}
	for i, name := range want {
		if strings.TrimSpace(header[i]) != name {
			return nil, fmt.Errorf("en: %s: column %d is %q, want %q", file, i+1, header[i], name)
		}
	}

	var (
		cats []nickguard.Category
		errs []error
	)
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("en: %s: %w", file, err))
			break
		}
		line, _ := cr.FieldPos(0)
		off, err := parseDefault(rec[2])
		if err != nil {
			errs = append(errs, fmt.Errorf("en: %s: line %d: %w", file, line, err))
			continue
		}
		name := strings.TrimSpace(rec[0])
		if name == "" {
			errs = append(errs, fmt.Errorf("en: %s: line %d: empty name", file, line))
			continue
		}
		cats = append(cats, nickguard.Category{
			Name:        name,
			Group:       strings.TrimSpace(rec[1]),
			DefaultOff:  off,
			Description: strings.TrimSpace(rec[3]),
		})
	}
	return cats, errors.Join(errs...)
}

// parseDefault reads the default column of categories.csv: "on" or "off",
// in any case. It reports whether the category is off by default.
func parseDefault(v string) (off bool, err error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on":
		return false, nil
	case "off":
		return true, nil
	}
	return false, fmt.Errorf("invalid default %q: want on or off", v)
}
