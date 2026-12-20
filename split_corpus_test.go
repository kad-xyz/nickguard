package nickguard_test

import (
	"strings"
	"testing"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/lang/ru"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

// hasSeparator reports whether nick has a rune that is neither a letter nor
// a number.
func hasSeparator(nick string) bool {
	return strings.ContainsFunc(nick, normalize.DefaultSeparator)
}

// TestSplitWordsCorpus runs the reference corpora through a guard with
// WithSplitWords. A nickname without separators must get the same decision
// as without the option: the option only concerns words broken by
// separators. Nicknames of the pass corpora that the option decides, and
// pairs of neighbouring pass lines joined with a space that it decides, are
// logged: they show the cost of the option, not a failure.
func TestSplitWordsCorpus(t *testing.T) {
	plain, err := nickguard.New(nickguard.WithPacks(ru.Pack(), en.Pack()))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	split, err := nickguard.New(nickguard.WithPacks(ru.Pack(), en.Pack()), nickguard.WithSplitWords())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, name := range []string{"pass_ru.txt", "pass_en.txt", "block_ru.txt", "block_en.txt"} {
		block := strings.HasPrefix(name, "block_")
		entries := readCorpus(t, name, block)
		var hits, joinHits, joins int
		for i, e := range entries {
			d := split.Check(e.nick)
			if !hasSeparator(e.nick) {
				if want := plain.Check(e.nick).Action; d.Action != want {
					t.Errorf("%s:%d: %q has no separators: got %s with split words, %s without",
						name, e.line, e.nick, d.Action, want)
				}
			}
			if block {
				continue
			}
			if d.Action != rule.None {
				hits++
				t.Logf("%s:%d: %q: %s; %s", name, e.line, e.nick, d.Action, describe(d))
			}
			if i+1 < len(entries) {
				joins++
				pair := e.nick + " " + entries[i+1].nick
				if d := split.Check(pair); d.Action != rule.None {
					joinHits++
					t.Logf("%s:%d: joined %q: %s; %s", name, e.line, pair, d.Action, describe(d))
				}
			}
		}
		if !block {
			t.Logf("%s: %d of %d nicknames and %d of %d joined pairs decided with split words",
				name, hits, len(entries), joinHits, joins)
		}
	}
}
