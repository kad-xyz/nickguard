//go:build integration

package integration_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/kad-xyz/nickguard/rule"
	"github.com/kad-xyz/nickguard/source/postgres"
)

const image = "postgres:16-alpine"

// dsn is the connection string of the container shared by all tests. Each
// test uses its own table and channel names.
var dsn string

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	ctx := context.Background()
	ctr, err := tcpostgres.Run(ctx, image,
		tcpostgres.WithDatabase("nickguard"),
		tcpostgres.WithUsername("nickguard"),
		tcpostgres.WithPassword("nickguard"),
		tcpostgres.BasicWaitStrategies(),
	)
	if ctr != nil {
		defer func() {
			if err := testcontainers.TerminateContainer(ctr); err != nil {
				fmt.Fprintln(os.Stderr, "terminate container:", err)
			}
		}()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "start postgres:", err)
		return 1
	}
	dsn, err = ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		fmt.Fprintln(os.Stderr, "connection string:", err)
		return 1
	}
	return m.Run()
}

func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// newAdmin opens a plain connection outside any pool, used to change data
// and to terminate other sessions.
func newAdmin(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

// apply runs the migration for table and channel.
func apply(t *testing.T, conn *pgx.Conn, table, channel string) {
	t.Helper()
	sql, err := postgres.MigrationSQL(table, channel)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(context.Background(), sql); err != nil {
		t.Fatalf("apply migration: %v", err)
	}
}

func exec(t *testing.T, conn *pgx.Conn, sql string, args ...any) {
	t.Helper()
	if _, err := conn.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func insertRule(t *testing.T, conn *pgx.Conn, table, pattern, action, match string) int64 {
	t.Helper()
	var id int64
	q := `INSERT INTO "` + table + `" (pattern, action, match) VALUES ($1, $2, $3) RETURNING id`
	if err := conn.QueryRow(context.Background(), q, pattern, action, match).Scan(&id); err != nil {
		t.Fatalf("insert %q: %v", pattern, err)
	}
	return id
}

func eventually(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %v waiting for %s", timeout, what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitEvent(t *testing.T, ch <-chan struct{}, timeout time.Duration, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(timeout):
		t.Fatalf("no event within %v: %s", timeout, what)
	}
}

func drain(ch <-chan struct{}) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

// listenerPIDs returns the backends whose last statement was LISTEN on
// channel.
func listenerPIDs(t *testing.T, admin *pgx.Conn, channel string) []int32 {
	t.Helper()
	rows, err := admin.Query(context.Background(),
		`SELECT pid FROM pg_stat_activity
		 WHERE datname = current_database() AND pid <> pg_backend_pid() AND query = $1`,
		`LISTEN "`+channel+`"`)
	if err != nil {
		t.Fatal(err)
	}
	pids, err := pgx.CollectRows(rows, pgx.RowTo[int32])
	if err != nil {
		t.Fatal(err)
	}
	return pids
}

// waitListener waits until exactly one session listens on channel, other
// than the ones in skip, and returns its pid.
func waitListener(t *testing.T, admin *pgx.Conn, channel string, skip ...int32) int32 {
	t.Helper()
	var pid int32
	eventually(t, 10*time.Second, "a LISTEN session on "+channel, func() bool {
		for _, p := range listenerPIDs(t, admin, channel) {
			if !containsPID(skip, p) {
				pid = p
				return true
			}
		}
		return false
	})
	return pid
}

func containsPID(pids []int32, p int32) bool {
	for _, x := range pids {
		if x == p {
			return true
		}
	}
	return false
}

func TestMigrationIsRepeatable(t *testing.T) {
	admin := newAdmin(t)
	apply(t, admin, "repeat_rules", "repeat_chan")
	apply(t, admin, "repeat_rules", "repeat_chan")
	var n int
	if err := admin.QueryRow(context.Background(), `SELECT count(*) FROM "repeat_rules_version"`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("version table has %d rows, want 1", n)
	}
}

func TestLoad(t *testing.T) {
	ctx := context.Background()
	admin := newAdmin(t)
	apply(t, admin, "load_rules", "load_chan")
	src := postgres.New(newPool(t), postgres.WithTable("load_rules"), postgres.WithChannel("load_chan"))

	rules, err := src.Load(ctx)
	if err != nil {
		t.Fatalf("Load on empty table: %v", err)
	}
	if len(rules) != 0 {
		t.Fatalf("Load on empty table = %v", rules)
	}

	exec(t, admin, `INSERT INTO "load_rules"
		(pattern, action, match, category, locale, severity, source, source_url, attribution)
		VALUES ('ass', 'block', 'token', 'profanity', 'en', 3, 'test', 'https://example.com/list', 'Example')`)
	exec(t, admin, `INSERT INTO "load_rules" (pattern, action, match, enabled) VALUES ('hidden', 'BLOCK', 'EXACT', false)`)
	exec(t, admin, `INSERT INTO "load_rules" (pattern, action, match) VALUES ('admin', 'RESERVED', 'EXACT')`)

	rules, err = src.Load(ctx)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := []rule.Rule{
		{
			Pattern: "ass", Category: "profanity", Locale: "en",
			Source: "test", SourceURL: "https://example.com/list", Attribution: "Example",
			Action: rule.Block, Match: rule.Token, Severity: 3,
		},
		{Pattern: "admin", Action: rule.Reserved, Match: rule.Exact},
	}
	if len(rules) != len(want) {
		t.Fatalf("Load = %+v, want %+v", rules, want)
	}
	for i := range want {
		if rules[i] != want[i] {
			t.Errorf("rule %d = %+v, want %+v", i, rules[i], want[i])
		}
	}
}

// badRows are rows that the schema rejects and Load would fail on.
var badRows = []struct {
	name, action, match string
	severity            int
}{
	{"unknown action", "NUKE", "EXACT", 0},
	{"none action", "NONE", "EXACT", 0},
	{"unknown match", "BLOCK", "FUZZY", 0},
	{"negative severity", "BLOCK", "EXACT", -1},
	{"severity too high", "BLOCK", "EXACT", 4},
}

// The schema refuses a row with an unknown action or match mode or a
// severity out of range, so a typo cannot be stored and break the load.
// Names in any case with spaces around them are accepted, as Load reads
// them.
func TestSchemaRejectsBadRows(t *testing.T) {
	ctx := context.Background()
	admin := newAdmin(t)
	apply(t, admin, "checked_rules", "checked_chan")
	for _, c := range badRows {
		t.Run(c.name, func(t *testing.T) {
			_, err := admin.Exec(ctx,
				`INSERT INTO "checked_rules" (pattern, action, match, severity) VALUES ('bad', $1, $2, $3)`,
				c.action, c.match, c.severity)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
				t.Errorf("insert: got %v, want a check violation (23514)", err)
			}
		})
	}
	exec(t, admin, `INSERT INTO "checked_rules" (pattern, action, match, severity) VALUES ('ok', ' block ', 'Token', 3)`)
}

// A table made without the checks (by hand, or by an older schema) can
// still hold a bad row: Load then fails and names the row.
func TestLoadRejectsBadRows(t *testing.T) {
	ctx := context.Background()
	admin := newAdmin(t)
	src := postgres.New(newPool(t), postgres.WithTable("bad_rules"), postgres.WithChannel("bad_chan"))
	for _, c := range badRows {
		t.Run(c.name, func(t *testing.T) {
			exec(t, admin, `DROP TABLE IF EXISTS "bad_rules"`)
			apply(t, admin, "bad_rules", "bad_chan")
			exec(t, admin, `ALTER TABLE "bad_rules" DROP CONSTRAINT "bad_rules_action_check",
				DROP CONSTRAINT "bad_rules_match_check", DROP CONSTRAINT "bad_rules_severity_check"`)
			insertRule(t, admin, "bad_rules", "fine", "BLOCK", "EXACT")
			var id int64
			if err := admin.QueryRow(ctx,
				`INSERT INTO "bad_rules" (pattern, action, match, severity) VALUES ('bad', $1, $2, $3) RETURNING id`,
				c.action, c.match, c.severity).Scan(&id); err != nil {
				t.Fatal(err)
			}
			rules, err := src.Load(ctx)
			if err == nil {
				t.Fatalf("Load = %+v, want an error", rules)
			}
			if !strings.Contains(err.Error(), "id "+strconv.FormatInt(id, 10)) {
				t.Errorf("error %q does not name row id %d", err, id)
			}
		})
	}
}

func TestVersionChangesOnEveryWrite(t *testing.T) {
	ctx := context.Background()
	admin := newAdmin(t)
	apply(t, admin, "ver_rules", "ver_chan")
	apply(t, admin, "other_rules", "other_chan")
	src := postgres.New(newPool(t), postgres.WithTable("ver_rules"), postgres.WithChannel("ver_chan"))

	seen := map[string]string{}
	step := func(name, sql string) {
		t.Helper()
		if sql != "" {
			exec(t, admin, sql)
		}
		v, err := src.Version(ctx)
		if err != nil {
			t.Fatalf("Version after %s: %v", name, err)
		}
		if prev, ok := seen[v]; ok {
			t.Fatalf("Version after %s = %s, same as after %s", name, v, prev)
		}
		seen[v] = name
	}
	step("migration", "")
	step("insert", `INSERT INTO "ver_rules" (pattern, action, match) VALUES ('x1', 'BLOCK', 'EXACT')`)
	step("update", `UPDATE "ver_rules" SET enabled = false`)
	step("delete", `DELETE FROM "ver_rules"`)
	exec(t, admin, `INSERT INTO "ver_rules" (pattern, action, match) VALUES ('x2', 'BLOCK', 'EXACT')`)
	step("insert again", "")
	step("truncate", `TRUNCATE "ver_rules"`)

	before, err := src.Version(ctx)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, admin, `INSERT INTO "other_rules" (pattern, action, match) VALUES ('x3', 'BLOCK', 'EXACT')`)
	after, err := src.Version(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Errorf("write to another table changed Version: %s -> %s", before, after)
	}
}

func TestVersionMissingTable(t *testing.T) {
	src := postgres.New(newPool(t), postgres.WithTable("missing_rules"))
	if _, err := src.Version(context.Background()); err == nil {
		t.Error("Version on a missing table: want an error")
	}
	if _, err := src.Load(context.Background()); err == nil {
		t.Error("Load on a missing table: want an error")
	}
}

func TestNotify(t *testing.T) {
	admin := newAdmin(t)
	apply(t, admin, "notify_rules", "notify_chan")
	src := postgres.New(newPool(t), postgres.WithTable("notify_rules"), postgres.WithChannel("notify_chan"))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := src.Notify(ctx)
	waitListener(t, admin, "notify_chan")

	select {
	case <-ch:
		t.Fatal("event before any change")
	case <-time.After(100 * time.Millisecond):
	}

	insertRule(t, admin, "notify_rules", "n1", "BLOCK", "EXACT")
	waitEvent(t, ch, 5*time.Second, "after insert")

	// Events are coalesced: many changes leave at most one pending event.
	for i := 0; i < 5; i++ {
		insertRule(t, admin, "notify_rules", "m"+strconv.Itoa(i), "BLOCK", "EXACT")
	}
	time.Sleep(200 * time.Millisecond)
	if n := len(ch); n > 1 {
		t.Errorf("%d pending events, want at most 1", n)
	}

	// Cancelling the context closes the dedicated connection.
	cancel()
	eventually(t, 10*time.Second, "the LISTEN session to close", func() bool {
		return len(listenerPIDs(t, admin, "notify_chan")) == 0
	})
}

func TestNotifyListenOff(t *testing.T) {
	admin := newAdmin(t)
	apply(t, admin, "quiet_rules", "quiet_chan")
	src := postgres.New(newPool(t), postgres.WithTable("quiet_rules"), postgres.WithChannel("quiet_chan"),
		postgres.WithListen(false))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := src.Notify(ctx)
	time.Sleep(200 * time.Millisecond)
	if pids := listenerPIDs(t, admin, "quiet_chan"); len(pids) != 0 {
		t.Fatalf("listening with WithListen(false): %v", pids)
	}
	insertRule(t, admin, "quiet_rules", "q1", "BLOCK", "EXACT")
	select {
	case <-ch:
		t.Error("event with WithListen(false)")
	case <-time.After(300 * time.Millisecond):
	}
}

func TestNotifySurvivesTerminatedSessions(t *testing.T) {
	ctx := context.Background()
	admin := newAdmin(t)
	apply(t, admin, "term_rules", "term_chan")
	src := postgres.New(newPool(t), postgres.WithTable("term_rules"), postgres.WithChannel("term_chan"))

	nctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := src.Notify(nctx)
	old := waitListener(t, admin, "term_chan")
	if _, err := src.Load(ctx); err != nil {
		t.Fatal(err)
	}

	// Kill every session of the database except the admin one: the
	// listener and the pooled connections.
	exec(t, admin, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid()`)

	waitListener(t, admin, "term_chan", old)
	waitEvent(t, ch, 5*time.Second, "after reconnect")
	drain(ch)

	insertRule(t, admin, "term_rules", "after_kill", "BLOCK", "EXACT")
	waitEvent(t, ch, 5*time.Second, "after insert following reconnect")

	eventually(t, 5*time.Second, "Load to return the new rule", func() bool {
		rules, err := src.Load(ctx)
		if err != nil {
			return false
		}
		for _, r := range rules {
			if r.Pattern == "after_kill" {
				return true
			}
		}
		return false
	})
}
