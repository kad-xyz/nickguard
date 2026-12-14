package nickguard_test

import (
	"strings"
	"testing"
	"time"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/normalize"
	"github.com/kad-xyz/nickguard/rule"
)

func TestCheckMaskedLetters(t *testing.T) {
	g := newGuard(t)
	d := expectAction(t, g, "f*ck", rule.Block)
	if len(d.Findings) != 1 || d.Findings[0].Code != "rule.match" || d.Findings[0].Span != (nickguard.Span{Start: 0, End: 4}) {
		t.Errorf("f*ck: findings %+v", d.Findings)
	}
	expectAction(t, g, "f*cker", rule.Block)
	expectAction(t, g, "f***", rule.None)
	expectAction(t, g, "****", rule.None)

	o := normalize.DefaultOptions()
	o.Wildcards = false
	off := newGuard(t, nickguard.WithNormalize(o))
	expectAction(t, off, "f*ck", rule.None)
}

// Review Focus 3: nicknames full of masks are checked in linear time.
func TestCheckLongMaskedNick(t *testing.T) {
	g := newGuard(t)
	tests := []struct {
		nick string
		want rule.Action
	}{
		{strings.Repeat("a*", 50000), rule.None},
		{"f" + strings.Repeat("*", 100000) + "k", rule.None},
		{strings.Repeat("*", 100002), rule.None},
		{strings.Repeat("f*ck_", 20000), rule.Block},
	}
	for _, tt := range tests {
		start := time.Now()
		d := g.Check(tt.nick)
		if el := time.Since(start); el > maskedTimeLimit {
			t.Errorf("Check of %d runes took %v, want under %v", len([]rune(tt.nick)), el, maskedTimeLimit)
		}
		if d.Action != tt.want {
			t.Errorf("%.20q...: Action = %s, want %s", tt.nick, d.Action, tt.want)
		}
	}
}
