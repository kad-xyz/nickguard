package nickguard_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/rule"
)

// A Decision encodes actions and match modes by name and decodes back.
func TestDecisionJSON(t *testing.T) {
	g, err := nickguard.New(nickguard.WithPacks(en.Pack()))
	if err != nil {
		t.Fatal(err)
	}
	d := g.Check("the_shit")
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`"Action":"BLOCK"`, `"Match":"TOKEN"`} {
		if !strings.Contains(s, want) {
			t.Errorf("json.Marshal(decision) = %s, want %s in it", s, want)
		}
	}
	var back nickguard.Decision
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Action != rule.Block || len(back.Findings) != len(d.Findings) ||
		back.Findings[0].Action != rule.Block || back.Findings[0].Rule.Match != rule.Token {
		t.Errorf("json.Unmarshal(%s) = %+v", s, back)
	}

	b, err = json.Marshal(g.Check("Scunthorpe"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"Action":"NONE"`) {
		t.Errorf("json.Marshal(decision) = %s, want \"Action\":\"NONE\"", b)
	}
	if err := json.Unmarshal(b, &back); err != nil || back.Action != rule.None {
		t.Errorf("json.Unmarshal(%s) = %+v, %v", b, back, err)
	}
}
