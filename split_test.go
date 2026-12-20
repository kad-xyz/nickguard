package nickguard_test

import (
	"testing"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/lang/ru"
	"github.com/kad-xyz/nickguard/rule"
)

type splitCase struct {
	nick   string
	action rule.Action
	span   nickguard.Span // checked when action decides
}

func checkSplit(t *testing.T, g *nickguard.Guard, cases []splitCase) {
	t.Helper()
	for _, tc := range cases {
		d := g.Check(tc.nick)
		if d.Action != tc.action {
			t.Errorf("Check(%q).Action = %v, want %v (findings %+v)", tc.nick, d.Action, tc.action, d.Findings)
			continue
		}
		if !tc.action.Decides() {
			continue
		}
		if len(d.Findings) == 0 || d.Findings[0].Span != tc.span {
			t.Errorf("Check(%q).Findings = %+v, want the first span %+v", tc.nick, d.Findings, tc.span)
		}
	}
}

func splitGuard(t *testing.T, opts ...nickguard.Option) *nickguard.Guard {
	t.Helper()
	g, err := nickguard.New(append([]nickguard.Option{nickguard.WithPacks(ru.Pack(), en.Pack())}, opts...)...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return g
}

// TestSplitWordsOff pins the default: a word split by separators in the
// middle of a letter run is not matched.
func TestSplitWordsOff(t *testing.T) {
	checkSplit(t, splitGuard(t), []splitCase{
		{nick: "ху й", action: rule.None},
		{nick: "sh_it", action: rule.None},
		{nick: "Вася ху й", action: rule.None},
	})
}

func TestSplitWords(t *testing.T) {
	g := splitGuard(t, nickguard.WithSplitWords())
	checkSplit(t, g, []splitCase{
		{nick: "ху й", action: rule.Block, span: nickguard.Span{Start: 0, End: 4}},
		{nick: "Вася ху й", action: rule.Block, span: nickguard.Span{Start: 5, End: 9}},
		{nick: "sh_it", action: rule.Block, span: nickguard.Span{Start: 0, End: 5}},
		{nick: "су ка", action: rule.Block, span: nickguard.Span{Start: 0, End: 5}},
		{nick: "х у й", action: rule.Block, span: nickguard.Span{Start: 0, End: 5}},
		{nick: "Мох Уй", action: rule.None},
		{nick: "Застрахуй", action: rule.None},
		// Number codes keep their own rules.
		{nick: "2_2_8", action: rule.None},
	})
}

// TestSplitWordsAllow checks that the option does not widen an ALLOW rule:
// "m_ass" is not the allowed word "mass".
func TestSplitWordsAllow(t *testing.T) {
	pack := en.Pack(en.WithoutRules())
	pack.Rules = []rule.Rule{
		r("ass", rule.Token, rule.Block, "profanity", "en"),
		r("mass", rule.Token, rule.Allow, "", "en"),
	}
	for _, split := range []bool{false, true} {
		opts := []nickguard.Option{nickguard.WithPacks(pack)}
		if split {
			opts = append(opts, nickguard.WithSplitWords())
		}
		g, err := nickguard.New(opts...)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		checkSplit(t, g, []splitCase{
			{nick: "m_ass", action: rule.Block, span: nickguard.Span{Start: 2, End: 5}},
			{nick: "mass", action: rule.None},
		})
	}
}

func TestSplitWordsReload(t *testing.T) {
	g := splitGuard(t, nickguard.WithSplitWords(), nickguard.WithSources(newStub("s", r("зюк", rule.Token, rule.Block, "profanity", "ru"))))
	reload(t, g)
	checkSplit(t, g, []splitCase{
		{nick: "ху й", action: rule.Block, span: nickguard.Span{Start: 0, End: 4}},
	})
}
