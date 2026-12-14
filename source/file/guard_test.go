package file_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
	"github.com/kad-xyz/nickguard/source/file"
)

// replaceFile writes content next to path and renames it into place, so
// the source never sees a half-written file.
func replaceFile(t *testing.T, path, content string) {
	t.Helper()
	tmp := filepath.Join(filepath.Dir(path), ".tmp")
	writeFile(t, tmp, content)
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

// enPack is a minimal pack for the "en" rules of the test: one view that
// keeps Latin letters as they are.
func enPack() nickguard.Pack {
	return nickguard.Pack{
		Name: "en",
		Language: &normalize.Language{
			Code:     "en",
			Alphabet: func(r rune) bool { return r >= 'a' && r <= 'z' },
			Views:    []normalize.View{{Name: "lat", Map: map[rune]string{}}},
		},
	}
}

func TestGuardRunPicksUpNewRules(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.csv")
	writeFile(t, path, csvRules("foo;BLOCK;TOKEN;;en"))

	src := file.New(dir, file.WithInterval(20*time.Millisecond))
	g, err := nickguard.New(nickguard.WithPacks(enPack()), nickguard.WithSources(src))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := g.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if d := g.Check("foo"); d.Action != rule.Block {
		t.Fatalf("Check(foo).Action = %v, want Block", d.Action)
	}
	if d := g.Check("bar"); d.Action == rule.Block {
		t.Fatalf("Check(bar) blocked before the rule was added")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = g.Run(ctx)
	}()

	replaceFile(t, path, csvRules("foo;BLOCK;TOKEN;;en", "bar;BLOCK;TOKEN;;en"))

	deadline := time.Now().Add(5 * time.Second)
	for g.Check("bar").Action != rule.Block {
		if time.Now().After(deadline) {
			t.Fatal("Check(bar) not blocked within 5 seconds of the file change")
		}
		time.Sleep(5 * time.Millisecond)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after the context was cancelled")
	}
}
