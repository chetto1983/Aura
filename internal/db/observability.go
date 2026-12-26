package db

import (
	"context"

	"github.com/chetto1983/aura/internal/obs"
	"github.com/jackc/pgx/v5"
)

const dbMeterScope = "github.com/chetto1983/aura/internal/db"

// The database boundaries trace only inside another boundary's trace: at idle the per-second
// loops sent about 22,000 root spans a minute of a lone transaction or query
// (plan 2026-12-26-idle-cost, Task 3). Their metrics still count every call.
var dbTransactionBoundary = obs.NewGlobalBoundary(dbMeterScope, obs.BoundaryConfig{
	Operation: "db_transaction", Count: obs.DBCallsID, Duration: obs.DBDurationID, ChildOnly: true,
})

var dbQueryBoundary = obs.NewGlobalBoundary(dbMeterScope, obs.BoundaryConfig{
	Operation: "db_query", Count: obs.DBCallsID, Duration: obs.DBDurationID, ChildOnly: true,
})

type queryBoundaryContextKey struct{}

type queryBoundaryTracer struct{}

func (queryBoundaryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	ctx, end := dbQueryBoundary.Start(ctx)
	return context.WithValue(ctx, queryBoundaryContextKey{}, end)
}

func (queryBoundaryTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	if end, ok := ctx.Value(queryBoundaryContextKey{}).(*obs.BoundaryEnd); ok {
		end.End(data.Err)
	}
}
