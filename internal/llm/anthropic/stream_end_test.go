package anthropic

import (
	"context"
	"errors"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/ssestream"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
)

// streamEndError's order: the idle watchdog first, then a caller's context that is done, and
// only then the provider's own error. A context that ends while the provider reports an error
// on the same body is the caller's stop, never a provider fault to retry or show.
func TestStreamEndErrorOrder(t *testing.T) {
	provider := errors.New("connection reset by peer")
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, stop := context.WithTimeout(context.Background(), 0)
	defer stop()
	for name, tc := range map[string]struct {
		ctx       context.Context
		idle      bool
		streamErr error
		want      error
	}{
		"idle outranks a done context and a provider error": {cancelled, true, provider, openai_compat.ErrStreamIdleTimeout},
		"a cancel outranks a provider error":                {cancelled, false, provider, context.Canceled},
		"a deadline outranks a provider error":              {expired, false, provider, context.DeadlineExceeded},
		"a live context reads the provider error":           {context.Background(), false, provider, provider},
		"a clean end before message_stop is incomplete":     {context.Background(), false, nil, ErrStreamIncomplete},
	} {
		t.Run(name, func(t *testing.T) {
			stream := ssestream.NewStream[anthropic.BetaRawMessageStreamEventUnion](nil, tc.streamErr)
			got := streamEndError(tc.ctx, stream, func() bool { return tc.idle }, houseKey)
			if !errors.Is(got, tc.want) {
				t.Fatalf("streamEndError = %v, want %v", got, tc.want)
			}
		})
	}
}
