package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/obs"
	"github.com/google/uuid"
)

// endingClient ends its one call on err, at the open or after a partial delta, and runs
// before first: a Stop cancels the run's context just as the provider's stream ends on it.
type endingClient struct {
	before func()
	atOpen bool
	err    error
}

func (c endingClient) Stream(context.Context, llm.Request) (<-chan llm.Chunk, error) {
	c.before()
	if c.atOpen {
		return nil, c.err
	}
	ch := make(chan llm.Chunk, 2)
	ch <- llm.Chunk{Text: "partial"}
	ch <- llm.Chunk{Err: c.err}
	close(ch)
	return ch, nil
}

// A Stop the operator asked for is not an LLM failure: it logs at INFO, stays out of the
// LLM error metric and ends the turn as canceled. A deadline is a timeout and stays an error,
// and so does a canceled error that no Stop of the run explains.
func TestAStopIsNotAnLLMError(t *testing.T) {
	for name, tc := range map[string]struct {
		stop      bool
		runLasts  time.Duration
		atOpen    bool
		err       error
		wantLog   string
		wantClass string
		wantCount int64
		wantTurn  string
	}{
		"stop mid-stream": {stop: true, err: context.Canceled, wantLog: "agent llm call stopped by the caller", wantClass: "canceled", wantTurn: "canceled"},
		"stop at open":    {stop: true, atOpen: true, err: context.Canceled, wantLog: "agent llm call stopped by the caller", wantClass: "canceled", wantTurn: "canceled"},
		"deadline":        {err: context.DeadlineExceeded, wantLog: "agent llm call error", wantClass: "timeout", wantCount: 1, wantTurn: "stream_error"},
		"canceled by the provider on a live run": {err: fmt.Errorf("upstream: %w", context.Canceled),
			wantLog: "agent llm call error", wantClass: "canceled", wantCount: 1, wantTurn: "stream_error"},
		"canceled after the run's own deadline": {runLasts: 200 * time.Millisecond, err: context.Canceled,
			wantLog: "agent llm call error", wantClass: "canceled", wantCount: 1, wantTurn: "stream_error"},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			before := func() {}
			if tc.stop {
				before = cancel
			}
			if tc.runLasts > 0 {
				ctx, cancel = context.WithTimeout(ctx, tc.runLasts)
				defer cancel()
				before = func() { <-ctx.Done() }
			}
			a := NewLlmAgent(LlmAgentConfig{
				Client:     endingClient{before: before, atOpen: tc.atOpen, err: tc.err},
				LLM:        llm.Config{Model: "m", Provider: "openrouter", TotalTimeoutSec: 30},
				Registry:   tools.NewRegistry(),
				PreviewCap: 1024,
				RunDir:     t.TempDir(),
				SessionID:  "stop-log",
				UserTurns:  []llm.Message{{Role: llm.RoleUser, Content: "ciao"}},
			})
			b, err := NewBudget(BudgetOptions{MaxSteps: new(3)})
			if err != nil {
				t.Fatalf("NewBudget: %v", err)
			}
			errorsBefore := metricMapInt(metrics.legacy.llmErrorsTotal, tc.wantClass)
			turnLabel := obs.NormalizeAttribute(obs.AttributeOutcome, tc.wantTurn)
			turnsBefore := metricMapInt(metrics.legacy.turnTotal, turnLabel)

			_, runErr := drainRun(a.Run(InvocationContext{Ctx: ctx, RequestID: uuid.Must(uuid.NewV7()), Budget: b}))
			if !errors.Is(runErr, tc.err) {
				t.Fatalf("run ended on %v, want %v", runErr, tc.err)
			}
			if !strings.Contains(logs.String(), tc.wantLog) {
				t.Fatalf("log lacks %q:\n%s", tc.wantLog, logs.String())
			}
			if tc.stop && strings.Contains(logs.String(), "level=ERROR") {
				t.Fatalf("a stop logged an error:\n%s", logs.String())
			}
			if got := metricMapInt(metrics.legacy.llmErrorsTotal, tc.wantClass) - errorsBefore; got != tc.wantCount {
				t.Fatalf("LLM errors %q grew by %d, want %d", tc.wantClass, got, tc.wantCount)
			}
			if got := metricMapInt(metrics.legacy.turnTotal, turnLabel) - turnsBefore; got != 1 {
				t.Fatalf("turns %q grew by %d, want 1", turnLabel, got)
			}
		})
	}
}
