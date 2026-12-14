//go:build integration && e2e

package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/ru"
	"github.com/kad-xyz/nickguard/rule"
	"github.com/kad-xyz/nickguard/source/postgres"
)

// TestGuardRunPicksUpRules runs a Guard over the source and checks that new
// rows take effect without a restart, also after the database has killed
// every session.
func TestGuardRunPicksUpRules(t *testing.T) {
	admin := newAdmin(t)
	apply(t, admin, "e2e_rules", "e2e_chan")
	src := postgres.New(newPool(t),
		postgres.WithTable("e2e_rules"),
		postgres.WithChannel("e2e_chan"),
		postgres.WithInterval(200*time.Millisecond),
	)

	g, err := nickguard.New(nickguard.WithPacks(ru.Pack()), nickguard.WithSources(src))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := g.Reload(ctx); err != nil {
		cancel()
		t.Fatalf("Reload: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = g.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()

	const first, second = "зюквайт", "зюкдаблью"
	for _, nick := range []string{first, second} {
		if d := g.Check(nick); d.Action != rule.None {
			t.Fatalf("Check(%q) before insert = %v, want None", nick, d.Action)
		}
	}

	insertRule(t, admin, "e2e_rules", first, "BLOCK", "EXACT")
	eventually(t, 2*time.Second, "the first rule to take effect", func() bool {
		return g.Check(first).Action == rule.Block
	})

	exec(t, admin, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid()`)

	insertRule(t, admin, "e2e_rules", second, "BLOCK", "EXACT")
	eventually(t, 5*time.Second, "the second rule to take effect after sessions were killed", func() bool {
		return g.Check(second).Action == rule.Block
	})
}
