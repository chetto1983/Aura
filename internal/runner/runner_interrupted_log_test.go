package runner

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

// A round the caller stopped is still recorded, but a Stop is not a failure to warn about:
// it logs at INFO. A deadline still warns.
func TestAStoppedRoundIsRecordedWithoutAWarning(t *testing.T) {
	for name, tc := range map[string]struct {
		end       func(context.Context) (context.Context, context.CancelFunc)
		wantLevel string
	}{
		"stop":     {context.WithCancel, "level=INFO"},
		"deadline": {func(ctx context.Context) (context.Context, context.CancelFunc) { return context.WithTimeout(ctx, 0) }, "level=WARN"},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })

			runner, conv, tracker := interruptedFixture(t)
			ctx, cancel := tc.end(context.Background())
			cancel()
			if err := runner.recordInterruptedRound(ctx, tracker, ctx.Err()); err != nil {
				t.Fatal(err)
			}
			if conv.appended != 1 {
				t.Fatalf("appended %d turns, want the interruption recorded once", conv.appended)
			}
			line := logs.String()
			if !strings.Contains(line, "round ended with no answer") || !strings.Contains(line, tc.wantLevel) {
				t.Fatalf("logged %q, want the interruption at %s", line, tc.wantLevel)
			}
		})
	}
}
