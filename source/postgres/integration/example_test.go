//go:build integration

package integration_test

import (
	"context"
	"log"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/source/postgres"
)

// Example_postgresSource connects a guard to a rule table in Postgres. The
// schema is created once with MigrationSQL; after that every change to the
// table reaches all instances of the service through LISTEN/NOTIFY, with
// version polling as a fallback.
func Example_postgresSource() {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}

	schema, err := postgres.MigrationSQL(postgres.DefaultTable, postgres.DefaultChannel)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := pool.Exec(ctx, schema); err != nil {
		log.Fatal(err)
	}

	g, err := nickguard.New(
		// The pack supplies the views rules are matched in; the rules
		// themselves come from the table alone.
		nickguard.WithPacks(en.Pack(en.WithoutRules())),
		nickguard.WithSources(postgres.New(pool)),
	)
	if err != nil {
		log.Fatal(err)
	}
	if err := g.Reload(ctx); err != nil {
		log.Printf("nickguard: %v", err)
	}
	go func() { _ = g.Run(ctx) }()
}
