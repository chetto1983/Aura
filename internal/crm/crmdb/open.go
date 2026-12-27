package crmdb

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// queryTimeout is how long Postgres works on one query before it gives up on its own, whatever
// becomes of the caller: a person's filter may be as heavy as its limits let it.
const queryTimeout = "10s"

// Open is a pool on the CRM's database, each query of which is bounded in time. A statement_timeout
// in the address wins.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("read the CRM database's address: %w", err)
	}
	if _, set := config.ConnConfig.RuntimeParams["statement_timeout"]; !set {
		config.ConnConfig.RuntimeParams["statement_timeout"] = queryTimeout
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("open the CRM database: %w", err)
	}
	return pool, nil
}
