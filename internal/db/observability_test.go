package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// TestDatabaseBoundariesTraceOnlyUnderAParentSpan: a query or transaction with no parent span
// sends no span, so the idle loops send no trace (plan 2026-12-26-idle-cost, Task 3), and one
// under a parent span is its child.
func TestDatabaseBoundariesTraceOnlyUnderAParentSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() {
		otel.SetTracerProvider(previous)
		_ = provider.Shutdown(context.Background())
	})

	run := func(ctx context.Context) {
		queryCtx := queryBoundaryTracer{}.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{SQL: "SELECT 1"})
		queryBoundaryTracer{}.TraceQueryEnd(queryCtx, nil, pgx.TraceQueryEndData{})
		_, end := dbTransactionBoundary.Start(ctx)
		end.End(nil)
	}

	run(context.Background())
	if spans := recorder.Ended(); len(spans) != 0 {
		t.Fatalf("calls with no parent span sent %d spans, want 0", len(spans))
	}
	parentCtx, parent := provider.Tracer("aura.test").Start(context.Background(), "agent.turn")
	run(parentCtx)
	parent.End()
	names := map[string]bool{}
	for _, span := range recorder.Ended() {
		if span.Name() == "agent.turn" {
			continue
		}
		if span.Parent().SpanID() != parent.SpanContext().SpanID() {
			t.Fatalf("%s is not a child of the parent span", span.Name())
		}
		names[span.Name()] = true
	}
	if !names["db_query"] || !names["db_transaction"] {
		t.Fatalf("child spans = %v, want db_query and db_transaction", names)
	}
}
