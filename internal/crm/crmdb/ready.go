package crmdb

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Ready brings the database at url to what this version runs on, seeds it if it is new, and opens it.
//
// The tables that are already there are checked before the migration too: on an installation switched
// off since an older Relaticle it would otherwise make the missing tables beside the old ones, and
// only then be refused.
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
	if err := checkColumns(ctx, pool, onlyTablesThere); err != nil {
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
