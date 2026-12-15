// Package postgres is a nickguard rule source backed by a Postgres table.
//
// The rule table is paired with a one-row version table. A statement-level
// trigger bumps the version on every insert, update, delete and truncate and
// sends the new version on a notification channel, so every service instance
// can pick up new rules without a restart: by polling Version, by listening
// through Notify, or both.
//
// Apply the schema with MigrationSQL (or migrations/001_init.sql for the
// default names) before using the source. Its CHECK constraints refuse rows
// with an unknown action or match mode or a severity out of range.
//
// Notify holds a session of its own for LISTEN, which does not work through
// PgBouncer in transaction pooling mode: there no events arrive and the
// rules are updated by polling only, at the WithInterval interval.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kad-xyz/nickguard/rule"
)

// Defaults.
const (
	DefaultTable    = "nickguard_rules"
	DefaultChannel  = "nickguard_rules"
	DefaultInterval = 30 * time.Second
)

const (
	// versionSuffix names the version table: <table>_version.
	versionSuffix = "_version"
	// maxIdentLen is the Postgres identifier limit (NAMEDATALEN - 1).
	maxIdentLen = 63
	// maxTableLen leaves room for the longest derived name, <table>_version.
	maxTableLen = maxIdentLen - len(versionSuffix)

	minBackoff   = 100 * time.Millisecond
	maxBackoff   = 30 * time.Second
	closeTimeout = 5 * time.Second
)

// Source loads rules from a Postgres table. It implements the nickguard
// Source, Versioned, Poller and Notifier interfaces. A Source is safe for
// concurrent use.
type Source struct {
	pool     *pgxpool.Pool
	table    string
	channel  string
	interval time.Duration
	listen   bool
}

// Option configures a Source.
type Option func(*Source)

// WithTable sets the rule table name. The default is "nickguard_rules".
// The version table is named <table>_version.
func WithTable(name string) Option {
	return func(s *Source) { s.table = name }
}

// WithChannel sets the notification channel name. The default is
// "nickguard_rules".
func WithChannel(name string) Option {
	return func(s *Source) { s.channel = name }
}

// WithInterval sets the version polling interval. The default is 30 seconds.
// A non-positive interval keeps the default.
func WithInterval(d time.Duration) Option {
	return func(s *Source) {
		if d > 0 {
			s.interval = d
		}
	}
}

// WithListen turns LISTEN/NOTIFY on or off. The default is on. When off,
// Notify returns a channel that never fires and changes are seen by polling.
func WithListen(on bool) Option {
	return func(s *Source) { s.listen = on }
}

// New returns a source reading from pool. It does no I/O. Table and channel
// names are checked when they are used: Load and Version return an error for
// an invalid name.
func New(pool *pgxpool.Pool, opts ...Option) *Source {
	s := &Source{
		pool:     pool,
		table:    DefaultTable,
		channel:  DefaultChannel,
		interval: DefaultInterval,
		listen:   true,
	}
	for _, o := range opts {
		if o != nil {
			o(s)
		}
	}
	return s
}

// Name returns "postgres:" followed by the table name.
func (s *Source) Name() string {
	return "postgres:" + s.table
}

// PollInterval returns how often the version should be polled.
func (s *Source) PollInterval() time.Duration {
	return s.interval
}

// Load reads the enabled rules in id order. A row with an unknown action or
// match mode, or with a severity out of range, makes Load fail with an error
// that names the row id.
func (s *Source) Load(ctx context.Context) ([]rule.Rule, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	q := "SELECT id, pattern, action, match, category, locale, severity, source, source_url, attribution FROM " +
		quoteIdent(s.table) + " WHERE enabled ORDER BY id"
	rows, err := s.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("postgres: load rules from %s: %w", s.table, err)
	}
	defer rows.Close()

	var rules []rule.Rule
	for rows.Next() {
		var (
			id                             int64
			pattern, action, match         string
			category, locale               string
			severity                       int16
			source, sourceURL, attribution *string
		)
		if err := rows.Scan(&id, &pattern, &action, &match, &category, &locale, &severity,
			&source, &sourceURL, &attribution); err != nil {
			return nil, fmt.Errorf("postgres: load rules from %s: %w", s.table, err)
		}
		r, err := toRule(pattern, action, match, category, locale, severity)
		if err != nil {
			return nil, fmt.Errorf("postgres: %s row id %d: %w", s.table, id, err)
		}
		r.Source = strings.TrimSpace(deref(source))
		r.SourceURL = strings.TrimSpace(deref(sourceURL))
		r.Attribution = strings.TrimSpace(deref(attribution))
		rules = append(rules, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: load rules from %s: %w", s.table, err)
	}
	return rules, nil
}

// Version returns the current value of the version table. It changes on
// every insert, update, delete and truncate of the rule table.
func (s *Source) Version(ctx context.Context) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	var v int64
	q := "SELECT version FROM " + quoteIdent(s.table+versionSuffix)
	if err := s.pool.QueryRow(ctx, q).Scan(&v); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("postgres: version table %s is empty", s.table+versionSuffix)
		}
		return "", fmt.Errorf("postgres: read version of %s: %w", s.table, err)
	}
	return strconv.FormatInt(v, 10), nil
}

// Notify listens on the notification channel and returns a channel that
// receives an event whenever the rule table may have changed. Events are
// coalesced: the channel has capacity 1 and a pending event absorbs new ones.
//
// Notify takes one dedicated connection from the pool and keeps it until ctx
// is cancelled. When the connection breaks it reconnects with exponential
// backoff up to 30 seconds and sends an event after each reconnect, since
// notifications may have been missed meanwhile; polling Version keeps working
// all along. The goroutine stops when ctx is cancelled; the returned channel
// is never closed.
//
// If listening is off, the pool is nil or the channel name is invalid, the
// returned channel never fires.
func (s *Source) Notify(ctx context.Context) <-chan struct{} {
	events := make(chan struct{}, 1)
	if !s.listen || s.pool == nil || ctx == nil || checkName("channel", s.channel, maxIdentLen) != nil {
		return events
	}
	go s.listenLoop(ctx, events)
	return events
}

// listenLoop keeps a LISTEN connection alive until ctx is cancelled.
func (s *Source) listenLoop(ctx context.Context, events chan<- struct{}) {
	backoff := minBackoff
	for attempt := 0; ; attempt++ {
		listened := s.listenOnce(ctx, events, attempt > 0)
		if ctx.Err() != nil {
			return
		}
		if listened {
			backoff = minBackoff
		}
		t := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

// listenOnce acquires a connection, takes it out of the pool, runs LISTEN
// and forwards notifications until the connection fails or ctx is
// cancelled. It reports whether LISTEN succeeded.
func (s *Source) listenOnce(ctx context.Context, events chan<- struct{}, reconnect bool) bool {
	pc, err := s.pool.Acquire(ctx)
	if err != nil {
		return false
	}
	// The connection carries LISTEN state, so it must not go back to the pool.
	conn := pc.Hijack()
	defer func() {
		cctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		defer cancel()
		_ = conn.Close(cctx)
	}()

	if _, err := conn.Exec(ctx, "LISTEN "+quoteIdent(s.channel)); err != nil {
		return false
	}
	if reconnect {
		signal(events)
	}
	for {
		if _, err := conn.WaitForNotification(ctx); err != nil {
			return true
		}
		signal(events)
	}
}

// signal sends an event without blocking; a pending event absorbs it.
func signal(events chan<- struct{}) {
	select {
	case events <- struct{}{}:
	default:
	}
}

// check validates the source before a query.
func (s *Source) check(ctx context.Context) error {
	if err := checkName("table", s.table, maxTableLen); err != nil {
		return err
	}
	if s.pool == nil {
		return errors.New("postgres: nil pool")
	}
	if ctx == nil {
		return errors.New("postgres: nil context")
	}
	return nil
}

// toRule converts the columns of one row into a rule. Values are trimmed
// and the pattern lower-cased, as rule.ParseCSV reads a CSV row.
func toRule(pattern, action, match, category, locale string, severity int16) (rule.Rule, error) {
	a, err := rule.ParseAction(action)
	if err != nil {
		return rule.Rule{}, err
	}
	m, err := rule.ParseMatchMode(match)
	if err != nil {
		return rule.Rule{}, err
	}
	if severity < 0 || severity > int16(rule.MaxSeverity) {
		return rule.Rule{}, fmt.Errorf("severity %d out of range 0..%d", severity, rule.MaxSeverity)
	}
	return rule.Rule{
		Pattern:  strings.ToLower(strings.TrimSpace(pattern)),
		Category: strings.TrimSpace(category),
		Locale:   strings.TrimSpace(locale),
		Action:   a,
		Match:    m,
		Severity: rule.Severity(severity),
	}, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// checkName reports whether name is a valid table or channel name:
// ^[a-z_][a-z0-9_]*$ and at most maxLen bytes.
func checkName(kind, name string, maxLen int) error {
	if !validName(name) {
		return fmt.Errorf("postgres: invalid %s name %q: want ^[a-z_][a-z0-9_]*$", kind, name)
	}
	if len(name) > maxLen {
		return fmt.Errorf("postgres: %s name %q is longer than %d bytes", kind, name, maxLen)
	}
	return nil
}

func validName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c == '_':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// quoteIdent quotes a name as an SQL identifier.
func quoteIdent(name string) string {
	return pgx.Identifier{name}.Sanitize()
}

// quoteLiteral quotes a string as an SQL string literal.
func quoteLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// MigrationSQL returns the SQL that creates the rule table, the version
// table and the trigger for the given table and channel names. It can be
// applied more than once. For an invalid name it returns "" and an error.
func MigrationSQL(table, channel string) (string, error) {
	if err := checkName("table", table, maxTableLen); err != nil {
		return "", err
	}
	if err := checkName("channel", channel, maxIdentLen); err != nil {
		return "", err
	}
	r := strings.NewReplacer(
		"{{table}}", quoteIdent(table),
		"{{version_table}}", quoteIdent(table+versionSuffix),
		"{{bump}}", quoteIdent(table+"_bump"),
		"{{touch}}", quoteIdent(table+"_touch"),
		"{{channel}}", quoteLiteral(channel),
	)
	return r.Replace(migrationTemplate), nil
}

// migrationTemplate is the schema; migrations/001_init.sql is this template
// with the default names.
const migrationTemplate = `-- nickguard rule source schema: rule table, version table and triggers.

CREATE TABLE IF NOT EXISTS {{table}} (
    id          bigserial   PRIMARY KEY,
    pattern     text        NOT NULL,
    action      text        NOT NULL
        CHECK (upper(btrim(action)) IN ('BLOCK', 'REVIEW', 'RESERVED', 'ALLOW', 'OFF', 'CANDIDATE')),
    match       text        NOT NULL
        CHECK (upper(btrim(match)) IN ('EXACT', 'TOKEN', 'PREFIX', 'SUFFIX', 'CONTAINS')),
    category    text        NOT NULL DEFAULT '',
    locale      text        NOT NULL DEFAULT '',
    severity    smallint    NOT NULL DEFAULT 0
        CHECK (severity BETWEEN 0 AND 3),
    source      text,
    source_url  text,
    attribution text,
    enabled     boolean     NOT NULL DEFAULT true,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (locale, pattern, match)
);

CREATE TABLE IF NOT EXISTS {{version_table}} (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    version   bigint  NOT NULL DEFAULT 0
);

INSERT INTO {{version_table}} (singleton, version) VALUES (true, 0)
ON CONFLICT (singleton) DO NOTHING;

CREATE OR REPLACE FUNCTION {{bump}}() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v bigint;
BEGIN
    UPDATE {{version_table}} SET version = version + 1 RETURNING version INTO v;
    PERFORM pg_notify({{channel}}, v::text);
    RETURN NULL;
END;
$$;

DROP TRIGGER IF EXISTS {{bump}} ON {{table}};
CREATE TRIGGER {{bump}}
    AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON {{table}}
    FOR EACH STATEMENT EXECUTE FUNCTION {{bump}}();

CREATE OR REPLACE FUNCTION {{touch}}() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS {{touch}} ON {{table}};
CREATE TRIGGER {{touch}}
    BEFORE UPDATE ON {{table}}
    FOR EACH ROW EXECUTE FUNCTION {{touch}}();
`
