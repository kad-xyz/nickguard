package file_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kad-xyz/nickguard/rule"
	"github.com/kad-xyz/nickguard/source/file"
)

const header = "pattern;action;match;category;locale\n"

// csvRules builds a rule file from "pattern;action;match;category;locale" rows.
func csvRules(rows ...string) string {
	return header + strings.Join(rows, "\n") + "\n"
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func load(t *testing.T, src *file.Source) []rule.Rule {
	t.Helper()
	rules, err := src.Load(context.Background())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return rules
}

func version(t *testing.T, src *file.Source) string {
	t.Helper()
	v, err := src.Version(context.Background())
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if v == "" {
		t.Fatal("Version: empty")
	}
	return v
}

func patterns(rules []rule.Rule) []string {
	out := make([]string, len(rules))
	for i, r := range rules {
		out[i] = r.Pattern + "/" + r.Action.String()
	}
	return out
}

func assertPatterns(t *testing.T, rules []rule.Rule, want ...string) {
	t.Helper()
	got := patterns(rules)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("rules = %v, want %v", got, want)
	}
}

func TestNewDefaults(t *testing.T) {
	src := file.New("/some/path")
	if got := src.PollInterval(); got != 10*time.Second {
		t.Errorf("PollInterval = %v, want 10s", got)
	}
	if got := src.Name(); !strings.Contains(got, "/some/path") {
		t.Errorf("Name = %q, want it to contain the path", got)
	}
	if got := file.New("x", file.WithInterval(20*time.Millisecond)).PollInterval(); got != 20*time.Millisecond {
		t.Errorf("WithInterval: PollInterval = %v, want 20ms", got)
	}
	if got := file.New("x", file.WithInterval(0), file.WithInterval(-time.Second)).PollInterval(); got != 10*time.Second {
		t.Errorf("non-positive WithInterval: PollInterval = %v, want 10s", got)
	}
}

func TestLoadSingleFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.csv")
	writeFile(t, path, "\xEF\xBB\xBF"+csvRules("Foo;BLOCK;TOKEN;profanity;en", "bar;REVIEW;CONTAINS;;en"))

	rules := load(t, file.New(path))
	assertPatterns(t, rules, "foo/BLOCK", "bar/REVIEW")
	if rules[0].Match != rule.Token || rules[0].Category != "profanity" || rules[0].Locale != "en" {
		t.Errorf("rule 0 = %+v", rules[0])
	}
}

func TestLoadSingleFileWithoutCSVExtension(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.txt")
	writeFile(t, path, csvRules("foo;BLOCK;TOKEN;;en"))
	assertPatterns(t, load(t, file.New(path)), "foo/BLOCK")
}

func TestLoadDirectoryLayersByName(t *testing.T) {
	dir := t.TempDir()
	// Created in reverse order: the load order must come from the names.
	writeFile(t, filepath.Join(dir, "20-override.csv"), csvRules("foo;OFF;TOKEN;;en", "baz;REVIEW;TOKEN;;en"))
	writeFile(t, filepath.Join(dir, "10-base.csv"), csvRules("foo;BLOCK;TOKEN;;en", "bar;BLOCK;TOKEN;;en"))

	assertPatterns(t, load(t, file.New(dir)), "foo/BLOCK", "bar/BLOCK", "foo/OFF", "baz/REVIEW")
}

func TestLoadDirectorySkipsHiddenAndOtherEntries(t *testing.T) {
	dir := t.TempDir()
	broken := "not;a;rule;file\nx;y\n"
	writeFile(t, filepath.Join(dir, "a.csv"), csvRules("foo;BLOCK;TOKEN;;en"))
	writeFile(t, filepath.Join(dir, ".hidden.csv"), broken)
	writeFile(t, filepath.Join(dir, ".hidden", "b.csv"), broken)
	writeFile(t, filepath.Join(dir, "..data", "c.csv"), broken)
	writeFile(t, filepath.Join(dir, "readme.txt"), broken)
	writeFile(t, filepath.Join(dir, "sub.csv", "d.csv"), broken) // a directory named *.csv
	writeFile(t, filepath.Join(dir, "nested", "e.csv"), broken)

	src := file.New(dir)
	assertPatterns(t, load(t, src), "foo/BLOCK")

	// Hidden and other entries do not affect the version either.
	v1 := version(t, src)
	writeFile(t, filepath.Join(dir, ".hidden.csv"), broken+"more\n")
	writeFile(t, filepath.Join(dir, "readme.txt"), "changed\n")
	if v2 := version(t, src); v2 != v1 {
		t.Errorf("version changed after editing skipped files")
	}
}

func TestLoadEmptyDirectory(t *testing.T) {
	src := file.New(t.TempDir())
	rules, err := src.Load(context.Background())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(rules) != 0 {
		t.Fatalf("rules = %v, want none", rules)
	}
	version(t, src)
}

func TestVersionTracksContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.csv")
	writeFile(t, path, csvRules("foo;BLOCK;TOKEN;;en"))
	src := file.New(dir)

	v1 := version(t, src)
	if v := version(t, src); v != v1 {
		t.Fatalf("version not stable: %s != %s", v, v1)
	}

	writeFile(t, path, csvRules("foo;BLOCK;TOKEN;;en", "bar;BLOCK;TOKEN;;en"))
	v2 := version(t, src)
	if v2 == v1 {
		t.Fatal("version did not change after editing the file")
	}

	writeFile(t, path, csvRules("foo;BLOCK;TOKEN;;en"))
	if v := version(t, src); v != v1 {
		t.Error("same content must give the same version")
	}

	// Renaming a file changes the version: names are hashed too.
	if err := os.Rename(path, filepath.Join(dir, "b.csv")); err != nil {
		t.Fatal(err)
	}
	if v := version(t, src); v == v1 {
		t.Error("version did not change after renaming the file")
	}

	// Adding a file changes the version.
	writeFile(t, filepath.Join(dir, "c.csv"), header)
	v3 := version(t, src)
	writeFile(t, filepath.Join(dir, "d.csv"), header)
	if v := version(t, src); v == v3 {
		t.Error("version did not change after adding a file")
	}
}

func TestReplaceFileByRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.csv")
	writeFile(t, path, csvRules("foo;BLOCK;TOKEN;;en"))

	for _, target := range []string{path, dir} {
		t.Run(filepath.Base(target), func(t *testing.T) {
			writeFile(t, path, csvRules("foo;BLOCK;TOKEN;;en"))
			src := file.New(target)
			v1 := version(t, src)

			tmp := filepath.Join(t.TempDir(), "new.csv")
			writeFile(t, tmp, csvRules("bar;REVIEW;TOKEN;;en"))
			if err := os.Rename(tmp, path); err != nil {
				t.Fatal(err)
			}

			if v := version(t, src); v == v1 {
				t.Error("version did not change after replacing the file")
			}
			assertPatterns(t, load(t, src), "bar/REVIEW")
		})
	}
}

// swapData atomically points root/..data at target, the way the kubelet
// updates a mounted ConfigMap.
func swapData(t *testing.T, root, target string) {
	t.Helper()
	tmp := filepath.Join(root, "..data_tmp")
	if err := os.Symlink(target, tmp); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(root, "..data")); err != nil {
		t.Fatal(err)
	}
}

func TestConfigMapSymlinkSwap(t *testing.T) {
	t.Run("directory link", func(t *testing.T) {
		// rules -> ..data -> ..ts1, then ..data -> ..ts2.
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "..ts1", "a.csv"), csvRules("foo;BLOCK;TOKEN;;en"))
		writeFile(t, filepath.Join(root, "..ts2", "a.csv"), csvRules("foo;BLOCK;TOKEN;;en", "bar;BLOCK;TOKEN;;en"))
		if err := os.Symlink("..ts1", filepath.Join(root, "..data")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("..data", filepath.Join(root, "rules")); err != nil {
			t.Fatal(err)
		}

		src := file.New(filepath.Join(root, "rules"))
		v1 := version(t, src)
		assertPatterns(t, load(t, src), "foo/BLOCK")

		swapData(t, root, "..ts2")
		if v := version(t, src); v == v1 {
			t.Error("version did not change after the symlink swap")
		}
		assertPatterns(t, load(t, src), "foo/BLOCK", "bar/BLOCK")
	})

	t.Run("mount directory", func(t *testing.T) {
		// The mount holds a.csv -> ..data/a.csv and ..data -> ..ts1.
		mount := t.TempDir()
		writeFile(t, filepath.Join(mount, "..ts1", "a.csv"), csvRules("foo;BLOCK;TOKEN;;en"))
		writeFile(t, filepath.Join(mount, "..ts2", "a.csv"), csvRules("baz;REVIEW;TOKEN;;en"))
		if err := os.Symlink("..ts1", filepath.Join(mount, "..data")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join("..data", "a.csv"), filepath.Join(mount, "a.csv")); err != nil {
			t.Fatal(err)
		}

		src := file.New(mount)
		v1 := version(t, src)
		assertPatterns(t, load(t, src), "foo/BLOCK")

		swapData(t, mount, "..ts2")
		if v := version(t, src); v == v1 {
			t.Error("version did not change after the symlink swap")
		}
		assertPatterns(t, load(t, src), "baz/REVIEW")
	})
}

func TestLoadParseErrorNamesFileAndLine(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.csv"), csvRules("foo;BLOCK;TOKEN;;en"))
	writeFile(t, filepath.Join(dir, "b.csv"), csvRules("bar;BLOCK;TOKEN;;en", "baz;NOPE;TOKEN;;en"))

	rules, err := file.New(dir).Load(context.Background())
	if err == nil {
		t.Fatalf("Load: want error, got rules %v", patterns(rules))
	}
	if rules != nil {
		t.Errorf("rules = %v, want nil on error", patterns(rules))
	}
	msg := err.Error()
	if !strings.Contains(msg, "b.csv") || !strings.Contains(msg, "line 3") {
		t.Errorf("error %q must name b.csv and line 3", msg)
	}
	if strings.Contains(msg, "a.csv") {
		t.Errorf("error %q must not name a.csv", msg)
	}
	var pe *rule.ParseError
	if !errors.As(err, &pe) || pe.Line != 3 {
		t.Errorf("errors.As(*rule.ParseError) = %v, line %d; want line 3", pe != nil, lineOf(pe))
	}
}

func lineOf(pe *rule.ParseError) int {
	if pe == nil {
		return 0
	}
	return pe.Line
}

func TestMissingPath(t *testing.T) {
	src := file.New(filepath.Join(t.TempDir(), "missing"))
	if _, err := src.Load(context.Background()); err == nil {
		t.Error("Load: want error for a missing path")
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Load: error %v, want os.ErrNotExist", err)
	}
	if _, err := src.Version(context.Background()); err == nil {
		t.Error("Version: want error for a missing path")
	}
	if _, err := file.New("").Load(context.Background()); err == nil {
		t.Error("Load: want error for an empty path")
	}
}

func TestCancelledContext(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.csv"), csvRules("foo;BLOCK;TOKEN;;en"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	src := file.New(dir)
	if _, err := src.Load(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Load: error %v, want context.Canceled", err)
	}
	if _, err := src.Version(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Version: error %v, want context.Canceled", err)
	}
}

func TestNilSourceDoesNotPanic(t *testing.T) {
	var src *file.Source
	_ = src.Name()
	_ = src.PollInterval()
	if _, err := src.Load(context.Background()); err == nil {
		t.Error("Load on nil source: want error")
	}
	if _, err := src.Version(context.Background()); err == nil {
		t.Error("Version on nil source: want error")
	}
}

func TestConcurrentCalls(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.csv")
	writeFile(t, path, csvRules("foo;BLOCK;TOKEN;;en"))
	src := file.New(dir)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_, _ = src.Load(context.Background())
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_, _ = src.Version(context.Background())
			}
		}()
	}
	for j := 0; j < 20; j++ {
		tmp := filepath.Join(dir, ".tmp")
		writeFile(t, tmp, csvRules("foo;BLOCK;TOKEN;;en", "bar;BLOCK;TOKEN;;en"))
		if err := os.Rename(tmp, path); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}
