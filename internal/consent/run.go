package consent

import "context"

type ctxKey struct{}

// WithContext puts a scheduled run's consent on ctx. Every agent_job run carries one, and an
// empty one allows no destructive call. No model field can set this context value.
func WithContext(ctx context.Context, c Consent) context.Context {
	return context.WithValue(ctx, ctxKey{}, c)
}

// FromContext returns the consent of the scheduled run ctx belongs to; ok is false outside a run.
func FromContext(ctx context.Context) (Consent, bool) {
	c, ok := ctx.Value(ctxKey{}).(Consent)
	return c, ok
}
