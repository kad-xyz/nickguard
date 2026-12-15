// Package ru is the Russian language pack: the alphabet, the "cyr" visual
// view, the "lat" transliteration view and the "mix" view for spellings that
// mix transliteration with look-alikes or digits for Cyrillic letters, the
// "num" view for offensive number codes ("228", "1488"), the built-in rules
// and their categories.
//
// The rules are embedded and parsed once, on first use. Pack and Language
// return fresh copies on every call, so a caller may change them, for
// example extend Views[i].Map, before passing the pack to nickguard.WithPacks.
package ru

import (
	"bytes"
	"embed"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"sync"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// code is the language code and the pack name.
const code = "ru"

//go:embed categories.csv data/*.csv
var files embed.FS

// Option configures Pack.
type Option func(*config)

type config struct {
	withoutRules bool
}

// WithoutRules returns the pack without its built-in rules: the language and
// the categories stay, so that only the caller's own rules are checked.
func WithoutRules() Option {
	return func(c *config) { c.withoutRules = true }
}

// Pack returns the Russian pack named "ru". It never panics: if the embedded
// data cannot be parsed, it returns what was parsed and Err reports the
// problem.
func Pack(opts ...Option) nickguard.Pack {
	var c config
	for _, o := range opts {
		if o != nil {
			o(&c)
		}
	}
	d := load()
	p := nickguard.Pack{
		Name:     code,
		Language: newLanguage(),
		Policies: map[string]nickguard.ViewPolicy{
			viewLat: {
				Actions:     []rule.Action{rule.Block, rule.Reserved},
				MinContains: minContainsLat,
			},
			viewMix: {
				Actions:     []rule.Action{rule.Block, rule.Reserved},
				MinContains: minContainsLat,
			},
			viewNum: {Numbers: true},
		},
		Categories: append([]nickguard.Category(nil), d.categories...),
	}
	if !c.withoutRules {
		p.Rules = append([]rule.Rule(nil), d.rules...)
	}
	return p
}

// Language returns a fresh copy of the Russian language definition.
func Language() *normalize.Language {
	return newLanguage()
}

// Err returns the error met while parsing the embedded data; normally nil.
func Err() error {
	return load().err
}

// data is the parsed embedded data. It is never changed after loading.
type data struct {
	rules      []rule.Rule
	categories []nickguard.Category
	err        error
}

var (
	loadOnce sync.Once
	loaded   data
)

// load parses the embedded data once.
func load() *data {
	loadOnce.Do(func() { loaded = parse(files) })
	return &loaded
}

// parse reads categories.csv and every data/*.csv file of fsys. A file that
// fails to parse is skipped and its error is reported; the rest is kept.
func parse(fsys fs.FS) data {
	var (
		d    data
		errs []error
	)

	cats, err := readCategories(fsys, "categories.csv")
	if err != nil {
		errs = append(errs, err)
	}
	d.categories = cats

	names, err := fs.Glob(fsys, "data/*.csv")
	if err != nil {
		errs = append(errs, err)
	}
	if len(names) == 0 && err == nil {
		errs = append(errs, errors.New("ru: no rule files embedded"))
	}
	for _, name := range names {
		rules, err := readRules(fsys, name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		d.rules = append(d.rules, rules...)
	}
	d.err = errors.Join(errs...)
	return d
}

// readRules parses one rule file.
func readRules(fsys fs.FS, name string) ([]rule.Rule, error) {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, fmt.Errorf("ru: %w", err)
	}
	rules, err := rule.ParseCSV(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("ru: %s: %w", name, err)
	}
	return rules, nil
}

// readCategories parses the category file: a semicolon-separated table with
// the header name;group;default;description. The default column is "on" or
// "off" (in any case): whether the category is checked when no category
// option names it.
func readCategories(fsys fs.FS, name string) ([]nickguard.Category, error) {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, fmt.Errorf("ru: %w", err)
	}

	cr := csv.NewReader(bytes.NewReader(b))
	cr.Comma = ';'
	cr.FieldsPerRecord = -1

	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("ru: %s: header: %w", name, err)
	}
	col := make(map[string]int, len(header))
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	for _, h := range []string{"name", "group", "default", "description"} {
		if _, ok := col[h]; !ok {
			return nil, fmt.Errorf("ru: %s: missing column %q", name, h)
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
			errs = append(errs, fmt.Errorf("ru: %s: %w", name, err))
			break
		}
		line, _ := cr.FieldPos(0)
		field := func(h string) string {
			if i := col[h]; i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		c := nickguard.Category{
			Name:        field("name"),
			Group:       field("group"),
			Description: field("description"),
		}
		if c.Name == "" {
			errs = append(errs, fmt.Errorf("ru: %s: line %d: empty name", name, line))
			continue
		}
		off, err := parseDefault(field("default"))
		if err != nil {
			errs = append(errs, fmt.Errorf("ru: %s: line %d: %w", name, line, err))
			continue
		}
		c.DefaultOff = off
		cats = append(cats, c)
	}
	return cats, errors.Join(errs...)
}

// parseDefault reads the default column of the category file: "on" or
// "off", in any case. It reports whether the category is off by default.
func parseDefault(v string) (off bool, err error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on":
		return false, nil
	case "off":
		return true, nil
	}
	return false, fmt.Errorf("invalid default %q: want on or off", v)
}
