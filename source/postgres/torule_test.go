package postgres

import (
	"testing"

	"github.com/kad-xyz/nickguard/rule"
)

// A row is read the way ParseCSV reads a CSV row: values trimmed, the
// pattern lower-cased, so the rule's key is that of the CSV rule.
func TestToRuleTrimsLikeCSV(t *testing.T) {
	r, err := toRule(" Shit ", " off ", "token", " profanity ", " en ", 0)
	if err != nil {
		t.Fatal(err)
	}
	want := rule.Rule{Pattern: "shit", Category: "profanity", Locale: "en", Action: rule.Off, Match: rule.Token}
	if r != want {
		t.Errorf("toRule = %+v, want %+v", r, want)
	}
}
