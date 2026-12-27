package crmdb

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// queryTimeout is how long Postgres works on one query before it gives up on its own, whatever
// becomes of the caller: a person's filter may be as heavy as its limits let it.
const queryTimeout = "10s"

// leastConns is the fewest connections the pool has. pgx counts CPUs, at least 4: on such a machine
// eight searches at once hold everybody else for seconds.
const leastConns = 10

// Open is a pool on the CRM's database, each query of which is bounded in time. A statement_timeout
// or a pool_max_conns in the address wins.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("read the CRM database's address: %w", err)
	}
	if _, set := config.ConnConfig.RuntimeParams["statement_timeout"]; !set {
		config.ConnConfig.RuntimeParams["statement_timeout"] = queryTimeout
	}
	// pgxpool takes its own settings out of what it reads, so whether the address named one is read
	// from the address again.
	asked, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("read the CRM database's address: %w", err)
	}
	if _, set := asked.RuntimeParams["pool_max_conns"]; !set {
		config.MaxConns = max(config.MaxConns, leastConns)
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("open the CRM database: %w", err)
	}
	return pool, nil
}
