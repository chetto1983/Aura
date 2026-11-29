package runner

import (
	"bytes"
	"cmp"
	"context"
	"log/slog"
	"strings"
	"testing"
)

func expired(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 0)
}

// A round the caller stopped is still recorded, but a Stop is not a failure to warn about:
// it logs at INFO. A deadline still warns, and so does a daemon that is shutting down, which
// cancels the same way a Stop does.
func TestAStoppedRoundIsRecordedWithoutAWarning(t *testing.T) {
	for name, tc := range map[string]struct {
		end       func(context.Context) (context.Context, context.CancelFunc)
		cause     error
		shutdown  bool
		wantLevel string
	}{
		"stop":                                   {end: context.WithCancel, wantLevel: "level=INFO"},
		"deadline":                               {end: expired, wantLevel: "level=WARN"},
		"canceled call after the run's deadline": {end: expired, cause: context.Canceled, wantLevel: "level=WARN"},
		"daemon shutdown":                        {end: context.WithCancel, shutdown: true, wantLevel: "level=WARN"},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })

			runner, conv, tracker := interruptedFixture(t)
			if tc.shutdown {
				runner.BeginShutdown()
			}
			ctx, cancel := tc.end(context.Background())
			cancel()
			if err := runner.recordInterruptedRound(ctx, tracker, cmp.Or(tc.cause, ctx.Err())); err != nil {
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
