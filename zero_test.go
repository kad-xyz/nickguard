package nickguard_test

import (
	"context"
	"testing"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/rule"
)

// A Guard that New did not create, the zero value or a nil pointer, does
// not panic: Check returns an empty decision, Reload and Run an error.
func TestZeroGuard(t *testing.T) {
	var zero nickguard.Guard
	var null *nickguard.Guard
	for name, g := range map[string]*nickguard.Guard{"zero": &zero, "nil": null} {
		d := g.Check("fuck")
		if d.Nick != "fuck" || d.Action != rule.None || len(d.Findings) != 0 {
			t.Errorf("%s: Check = %+v, want an empty decision for the nickname", name, d)
		}
		if err := g.Reload(context.Background()); err == nil {
			t.Errorf("%s: Reload: want an error", name)
		}
		if err := g.Run(context.Background()); err == nil {
			t.Errorf("%s: Run: want an error", name)
		}
		if d := g.Check("x"); d.Action != rule.None {
			t.Errorf("%s: Check after Reload = %+v, want an empty decision", name, d)
		}
	}
}
