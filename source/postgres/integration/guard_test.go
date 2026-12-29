//go:build integration

package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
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

// TestExampleGuardMatchesRules builds a guard the way Example_postgresSource
// and the README do, over the default schema, and checks that a rule of the
// table takes effect: without a pack the rules load but enter no view.
func TestExampleGuardMatchesRules(t *testing.T) {
	admin := newAdmin(t)
	apply(t, admin, postgres.DefaultTable, postgres.DefaultChannel)
	insertRule(t, admin, postgres.DefaultTable, "northwind", "BLOCK", "EXACT")

	var info nickguard.ReloadInfo
	g, err := nickguard.New(
		nickguard.WithPacks(en.Pack(en.WithoutRules())),
		nickguard.WithSources(postgres.New(newPool(t))),
		nickguard.WithOnReload(func(i nickguard.ReloadInfo) { info = i }),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if info.Rules != 1 || len(info.Warnings) != 0 {
		t.Errorf("reload: %d rules, warnings %q; want the one rule of the table and no warnings", info.Rules, info.Warnings)
	}
	if d := g.Check("northwind"); d.Action != rule.Block {
		t.Errorf("Check(%q) = %v, want Block", "northwind", d.Action)
	}
	if d := g.Check("southwind"); d.Action != rule.None {
		t.Errorf("Check(%q) = %v, want None", "southwind", d.Action)
	}
}
