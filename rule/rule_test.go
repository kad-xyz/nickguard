package rule

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseAction(t *testing.T) {
	tests := []struct {
		in   string
		want Action
	}{
		{"block", Block},
		{"BLOCK", Block},
		{" Block ", Block},
		{"review", Review},
		{"REVIEW", Review},
		{" Review ", Review},
		{"reserved", Reserved},
		{"RESERVED", Reserved},
		{" Reserved ", Reserved},
		{"allow", Allow},
		{"ALLOW", Allow},
		{" Allow ", Allow},
		{"off", Off},
		{"OFF", Off},
		{" Off ", Off},
		{"candidate", Candidate},
		{"CANDIDATE", Candidate},
		{" Candidate ", Candidate},
	}
	for _, tt := range tests {
		got, err := ParseAction(tt.in)
		if err != nil {
			t.Errorf("ParseAction(%q) error: %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParseAction(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestParseActionInvalid(t *testing.T) {
	for _, in := range []string{"x", "", "none", "blocked"} {
		if got, err := ParseAction(in); err == nil {
			t.Errorf("ParseAction(%q) = %v, want error", in, got)
		}
	}
}

func TestActionString(t *testing.T) {
	tests := []struct {
		a    Action
		want string
	}{
		{None, "NONE"},
		{Review, "REVIEW"},
		{Reserved, "RESERVED"},
		{Block, "BLOCK"},
		{Allow, "ALLOW"},
		{Off, "OFF"},
		{Candidate, "CANDIDATE"},
		{Action(200), "Action(200)"},
	}
	for _, tt := range tests {
		if got := tt.a.String(); got != tt.want {
			t.Errorf("Action(%d).String() = %q, want %q", uint8(tt.a), got, tt.want)
		}
	}
}

func TestActionDecides(t *testing.T) {
	want := map[Action]bool{
		None: false, Review: true, Reserved: true, Block: true,
		Allow: false, Off: false, Candidate: false, Action(200): false,
	}
	for a, w := range want {
		if got := a.Decides(); got != w {
			t.Errorf("%v.Decides() = %v, want %v", a, got, w)
		}
	}
}

func TestStricter(t *testing.T) {
	tests := []struct {
		a, b, want Action
	}{
		{Review, Block, Block},
		{Block, Review, Block},
		{Reserved, Review, Reserved},
		{Review, Reserved, Reserved},
		{None, Review, Review},
		{Review, None, Review},
		{Reserved, Block, Block},
		{None, None, None},
		{Block, Block, Block},
	}
	for _, tt := range tests {
		if got := Stricter(tt.a, tt.b); got != tt.want {
			t.Errorf("Stricter(%v, %v) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestParseMatchMode(t *testing.T) {
	tests := []struct {
		in   string
		want MatchMode
	}{
		{"exact", Exact},
		{"EXACT", Exact},
		{" Exact ", Exact},
		{"token", Token},
		{"TOKEN", Token},
		{" Token ", Token},
		{"prefix", Prefix},
		{"PREFIX", Prefix},
		{" Prefix ", Prefix},
		{"suffix", Suffix},
		{"SUFFIX", Suffix},
		{" Suffix ", Suffix},
		{"contains", Contains},
		{"CONTAINS", Contains},
		{" Contains ", Contains},
	}
	for _, tt := range tests {
		got, err := ParseMatchMode(tt.in)
		if err != nil {
			t.Errorf("ParseMatchMode(%q) error: %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParseMatchMode(%q) = %v, want %v", tt.in, got, tt.want)
		}
		if s := got.String(); s != tt.want.String() {
			t.Errorf("String() = %q", s)
		}
	}
}

func TestParseMatchModeInvalid(t *testing.T) {
	for _, in := range []string{"x", "", "word"} {
		if got, err := ParseMatchMode(in); err == nil {
			t.Errorf("ParseMatchMode(%q) = %v, want error", in, got)
		}
	}
}

func TestMatchModeString(t *testing.T) {
	tests := []struct {
		m    MatchMode
		want string
	}{
		{Exact, "EXACT"},
		{Token, "TOKEN"},
		{Prefix, "PREFIX"},
		{Suffix, "SUFFIX"},
		{Contains, "CONTAINS"},
		{MatchMode(0), "MatchMode(0)"},
	}
	for _, tt := range tests {
		if got := tt.m.String(); got != tt.want {
			t.Errorf("MatchMode(%d).String() = %q, want %q", uint8(tt.m), got, tt.want)
		}
	}
}

func TestRuleKey(t *testing.T) {
	r := Rule{Pattern: "ass", Locale: "en", Match: Token, Action: Block, Category: "profanity"}
	want := Key{Locale: "en", Pattern: "ass", Match: Token}
	if got := r.Key(); got != want {
		t.Errorf("Key() = %+v, want %+v", got, want)
	}
}

// The key is canonical in the way ParseCSV reads a row: the pattern is
// trimmed and lower-cased, the locale trimmed, so a rule built in Go or
// read from a database replaces the rule a CSV file would.
func TestKeyIsCanonical(t *testing.T) {
	want := Key{Locale: "en", Pattern: "fuck", Match: Token}
	for _, r := range []Rule{
		{Pattern: "fuck", Locale: "en", Match: Token},
		{Pattern: "Fuck", Locale: "en", Match: Token},
		{Pattern: " FUCK\t", Locale: " en ", Match: Token},
	} {
		if got := r.Key(); got != want {
			t.Errorf("Key of %+v = %+v, want %+v", r, got, want)
		}
	}
	parsed, err := ParseCSV(strings.NewReader("pattern;action;match;locale\n Fuck ;OFF;TOKEN; en \n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed[0].Key(); got != want {
		t.Errorf("Key of the parsed rule = %+v, want %+v", got, want)
	}
}

// Actions and match modes travel as their upper-case names, as in CSV.
func TestTextMarshaling(t *testing.T) {
	for a := None; a <= Candidate; a++ {
		b, err := a.MarshalText()
		if err != nil || string(b) != a.String() {
			t.Errorf("%v.MarshalText() = %q, %v; want %q", a, b, err, a.String())
		}
		var got Action
		if err := got.UnmarshalText([]byte(strings.ToLower(string(b)))); err != nil || got != a {
			t.Errorf("UnmarshalText(%q) = %v, %v; want %v", b, got, err, a)
		}
	}
	for m := Exact; m <= Contains; m++ {
		b, err := m.MarshalText()
		if err != nil || string(b) != m.String() {
			t.Errorf("%v.MarshalText() = %q, %v; want %q", m, b, err, m.String())
		}
		var got MatchMode
		if err := got.UnmarshalText(b); err != nil || got != m {
			t.Errorf("UnmarshalText(%q) = %v, %v; want %v", b, got, err, m)
		}
	}
	var a Action
	if err := a.UnmarshalText([]byte("SOMETIMES")); err == nil {
		t.Error("Action.UnmarshalText of an unknown name: want an error")
	}
	var m MatchMode
	if err := m.UnmarshalText([]byte("")); err == nil {
		t.Error("MatchMode.UnmarshalText of an empty name: want an error")
	}

	r := Rule{Pattern: "fuck", Action: Block, Match: Token}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); !strings.Contains(s, `"Action":"BLOCK"`) || !strings.Contains(s, `"Match":"TOKEN"`) {
		t.Errorf("json.Marshal(rule) = %s, want names", s)
	}
	var back Rule
	if err := json.Unmarshal(b, &back); err != nil || back != r {
		t.Errorf("json.Unmarshal(%s) = %+v, %v; want %+v", b, back, err, r)
	}
}
