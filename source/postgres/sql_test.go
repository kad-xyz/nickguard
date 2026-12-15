package postgres_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kad-xyz/nickguard/rule"
	"github.com/kad-xyz/nickguard/source/postgres"
)

// The interfaces from package nickguard, restated so the check does not
// depend on the root package.
var (
	_ interface {
		Name() string
		Load(ctx context.Context) ([]rule.Rule, error)
	} = (*postgres.Source)(nil)
	_ interface {
		Version(ctx context.Context) (string, error)
	} = (*postgres.Source)(nil)
	_ interface {
		Notify(ctx context.Context) <-chan struct{}
	} = (*postgres.Source)(nil)
	_ interface{ PollInterval() time.Duration } = (*postgres.Source)(nil)
)

func TestMigrationSQLDefaultsMatchFile(t *testing.T) {
	want, err := os.ReadFile("migrations/001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	got, err := postgres.MigrationSQL(postgres.DefaultTable, postgres.DefaultChannel)
	if err != nil {
		t.Fatalf("MigrationSQL: %v", err)
	}
	if got != string(want) {
		t.Errorf("MigrationSQL with default names differs from migrations/001_init.sql:\n%s", got)
	}
}

func TestMigrationSQLSubstitutesNames(t *testing.T) {
	got, err := postgres.MigrationSQL("my_rules", "my_chan")
	if err != nil {
		t.Fatalf("MigrationSQL: %v", err)
	}
	for _, want := range []string{
		`CREATE TABLE IF NOT EXISTS "my_rules" (`,
		`CREATE TABLE IF NOT EXISTS "my_rules_version" (`,
		`UPDATE "my_rules_version" SET version = version + 1`,
		`PERFORM pg_notify('my_chan', v::text);`,
		`AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON "my_rules"`,
		`EXECUTE FUNCTION "my_rules_bump"();`,
		`EXECUTE FUNCTION "my_rules_touch"();`,
		`UNIQUE (locale, pattern, match)`,
		`CHECK (upper(btrim(action)) IN ('BLOCK', 'REVIEW', 'RESERVED', 'ALLOW', 'OFF', 'CANDIDATE'))`,
		`CHECK (upper(btrim(match)) IN ('EXACT', 'TOKEN', 'PREFIX', 'SUFFIX', 'CONTAINS'))`,
		`CHECK (severity BETWEEN 0 AND 3)`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("MigrationSQL output lacks %q", want)
		}
	}
	for _, bad := range []string{"nickguard_rules", "{{", "}}"} {
		if strings.Contains(got, bad) {
			t.Errorf("MigrationSQL output contains %q", bad)
		}
	}
}

var invalidNames = []string{
	"",
	"a; drop",
	"a; drop table x",
	"Rules",
	"1rules",
	"rules-x",
	"rules x",
	`ru"les`,
	"ru'les",
	"схема",
	"rules$",
	"public.rules",
}

func TestMigrationSQLRejectsInvalidNames(t *testing.T) {
	for _, name := range invalidNames {
		if got, err := postgres.MigrationSQL(name, "ok"); err == nil || got != "" {
			t.Errorf("MigrationSQL(%q, ok) = %q, %v; want \"\" and an error", name, got, err)
		}
		if got, err := postgres.MigrationSQL("ok", name); err == nil || got != "" {
			t.Errorf("MigrationSQL(ok, %q) = %q, %v; want \"\" and an error", name, got, err)
		}
	}
}

func TestMigrationSQLNameLength(t *testing.T) {
	// The version table <table>_version must fit in 63 bytes.
	if _, err := postgres.MigrationSQL(strings.Repeat("a", 55), "ok"); err != nil {
		t.Errorf("55-byte table name: %v", err)
	}
	if _, err := postgres.MigrationSQL(strings.Repeat("a", 56), "ok"); err == nil {
		t.Error("56-byte table name: want an error")
	}
	if _, err := postgres.MigrationSQL("ok", strings.Repeat("a", 63)); err != nil {
		t.Errorf("63-byte channel name: %v", err)
	}
	if _, err := postgres.MigrationSQL("ok", strings.Repeat("a", 64)); err == nil {
		t.Error("64-byte channel name: want an error")
	}
}

func TestMigrationSQLAcceptsValidNames(t *testing.T) {
	for _, name := range []string{"_", "a", "_rules", "rules_2", "nickguard_rules"} {
		if _, err := postgres.MigrationSQL(name, name); err != nil {
			t.Errorf("MigrationSQL(%q, %q): %v", name, name, err)
		}
	}
}

func TestInvalidTableFailsWithoutDatabase(t *testing.T) {
	ctx := context.Background()
	for _, name := range invalidNames {
		src := postgres.New(nil, postgres.WithTable(name))
		if rules, err := src.Load(ctx); err == nil || rules != nil {
			t.Errorf("Load with table %q = %v, %v; want an error", name, rules, err)
		}
		if v, err := src.Version(ctx); err == nil || v != "" {
			t.Errorf("Version with table %q = %q, %v; want an error", name, v, err)
		}
	}
}

func TestNilPoolDoesNotPanic(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	src := postgres.New(nil)
	if _, err := src.Load(ctx); err == nil {
		t.Error("Load with nil pool: want an error")
	}
	if _, err := src.Version(ctx); err == nil {
		t.Error("Version with nil pool: want an error")
	}
	ch := src.Notify(ctx)
	if ch == nil {
		t.Fatal("Notify returned nil")
	}
	select {
	case <-ch:
		t.Error("Notify with nil pool fired")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestInvalidChannelNotifyNeverFires(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := postgres.New(nil, postgres.WithChannel("a; drop")).Notify(ctx)
	if ch == nil {
		t.Fatal("Notify returned nil")
	}
	select {
	case <-ch:
		t.Error("Notify with invalid channel fired")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestOptions(t *testing.T) {
	src := postgres.New(nil)
	if got := src.PollInterval(); got != 30*time.Second {
		t.Errorf("default PollInterval = %v, want 30s", got)
	}
	if got := src.Name(); got != "postgres:nickguard_rules" {
		t.Errorf("default Name = %q", got)
	}
	src = postgres.New(nil, postgres.WithInterval(5*time.Second), postgres.WithTable("my_rules"), nil)
	if got := src.PollInterval(); got != 5*time.Second {
		t.Errorf("PollInterval = %v, want 5s", got)
	}
	if got := src.Name(); got != "postgres:my_rules" {
		t.Errorf("Name = %q", got)
	}
	for _, d := range []time.Duration{0, -time.Second} {
		if got := postgres.New(nil, postgres.WithInterval(d)).PollInterval(); got != 30*time.Second {
			t.Errorf("WithInterval(%v): PollInterval = %v, want the 30s default", d, got)
		}
	}
}
