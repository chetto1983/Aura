package tools

import "context"

type scheduledRunCtxKey struct{}

// WithScheduledRun marks ctx as the dispatch of a scheduled task's run. A run writes its ledger
// rows into its task's origin conversation, the chat its trial ran in, so the gateway stamps
// the run id on them and a trial's evidence can leave them out.
func WithScheduledRun(ctx context.Context, runID string) context.Context {
	return context.WithValue(ctx, scheduledRunCtxKey{}, runID)
}

// ScheduledRunID returns the run WithScheduledRun marked, or "".
func ScheduledRunID(ctx context.Context) string {
	id, _ := ctx.Value(scheduledRunCtxKey{}).(string)
	return id
}
