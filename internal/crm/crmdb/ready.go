package crmdb

import (
	"context"
	"fmt"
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
	if err := checkRelaticle(ctx, pool); err != nil {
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

// checkRelaticle holds every table of an installation the service never migrated to its columns,
// before anything is made in it: the migration would make a table that is gone anew, empty, beside the
// records, and on one switched off since an older Relaticle it would add tables to a database that is
// then refused.
func checkRelaticle(ctx context.Context, pool *pgxpool.Pool) error {
	found, err := sqlc.New(pool).ColumnTypes(ctx, []string{"users", migrationsTable})
	if err != nil {
		return fmt.Errorf("read the CRM database's tables: %w", err)
	}
	there := map[string]bool{}
	for _, column := range found {
		there[column.TableName] = true
	}
	if there["users"] && !there[migrationsTable] {
		return CheckColumns(ctx, pool)
	}
	return nil
}
