package crmdb

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// Ready brings the database at url to what this version runs on, seeds it if it is new, and opens it.
func Ready(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := Open(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := prepare(ctx, url, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

func prepare(ctx context.Context, url string, pool *pgxpool.Pool) error {
	if err := beforeMigrating(ctx, pool); err != nil {
		return err
	}
	if err := Migrate(ctx, url); err != nil {
		return err
	}
	if err := CheckColumns(ctx, pool); err != nil {
		return err
	}
	return Seed(ctx, pool, time.Now())
}

// beforeMigrating holds an installation to the tables the service knows before anything in it is made
// or dropped. On one the service never migrated, the migration would make a table that is gone anew,
// empty, beside the records, and on one switched off since an older Relaticle it would add tables to a
// database that is then refused. On one that still has tables to drop, whoever made it, there is no
// way to have them back.
func beforeMigrating(ctx context.Context, pool *pgxpool.Pool) error {
	there, err := sqlc.New(pool).Tables(ctx)
	if err != nil {
		return fmt.Errorf("read the CRM database's tables: %w", err)
	}
	migrated := slices.Contains(there, migrationsTable)
	if migrated {
		if dropped, err := unusedDropped(ctx, pool); err != nil || dropped {
			return err
		}
	}
	var going []string
	for _, table := range unusedTables() {
		if slices.Contains(there, table) {
			going = append(going, table)
		}
	}
	if len(going) == 0 && (migrated || !slices.Contains(there, "users")) {
		return nil
	}
	if err := CheckColumns(ctx, pool); err != nil {
		return err
	}
	if len(going) == 0 {
		return nil
	}
	return logUnused(ctx, pool, going, there)
}
