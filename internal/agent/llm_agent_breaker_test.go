package agent_test

import (
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/google/uuid"
)

var errLost = errors.New("http2: client connection lost")

// breakerTurn runs one turn over the scripted streams and returns its answer, how many streams
// it asked for, and the error that ended it.
func breakerTurn(t *testing.T, breaker *llm.Breaker, streams ...agenttest.FakeTurn) (string, int, error) {
	t.Helper()
	client := agenttest.NewFakeClient(streams...)
	a := agent.NewLlmAgent(agent.LlmAgentConfig{
		Client: client, LLM: llm.Config{Model: "m", Provider: "p", TotalTimeoutSec: 30},
		Registry: tools.NewRegistry(), RunDir: t.TempDir(), SessionID: uuid.Must(uuid.NewV7()).String(),
		UserTurns: []llm.Message{{Role: llm.RoleUser, Content: "hi"}}, Breaker: breaker,
	})
	evs, err := collect(a.Run(newIC(t, agent.BudgetOptions{})))
	if err != nil {
		return "", client.CallCount(), err
	}
	return finalContent(t, evs), client.CallCount(), nil
}

func TestAnOutageOpensTheBreakerAfterThresholdTurns(t *testing.T) {
	t.Parallel()
	breaker := llm.NewDefaultBreaker()
	for turn := 1; turn <= llm.DefaultBreakerThreshold; turn++ {
		if err := breaker.Allow(); err != nil {
			t.Fatalf("the breaker opened after %d failed turns: %v", turn-1, err)
		}
		_, calls, err := breakerTurn(t, breaker, agenttest.FakeTurn{Err: errLost}, agenttest.FakeTurn{Err: errLost})
		if !errors.Is(err, errLost) || calls != 2 {
			t.Fatalf("turn %d ended on %v after %d calls, want the lost connection after its retry", turn, err, calls)
		}
	}
	if err := breaker.Allow(); !errors.Is(err, llm.ErrBreakerOpen) {
		t.Fatalf("%d failed turns left the breaker closed: %v", llm.DefaultBreakerThreshold, err)
	}
}

func TestAStreamLostTwiceCountsOnceInTheBreaker(t *testing.T) {
	t.Parallel()
	lost := agenttest.TextThenErr(errLost, "par")
	recovered := llm.NewBreaker(1, time.Hour)
	if answer, _, err := breakerTurn(t, recovered, lost, agenttest.TextChunks("stop", "ciao")); err != nil || answer != "ciao" {
		t.Fatalf("the retry of a lost stream answered %q, %v", answer, err)
	}
	if err := recovered.Allow(); err != nil {
		t.Fatalf("a turn that got its answer opened the breaker: %v", err)
	}
	failed := llm.NewBreaker(2, time.Hour)
	if _, calls, err := breakerTurn(t, failed, lost, lost); !errors.Is(err, errLost) || calls != 2 {
		t.Fatalf("a stream lost twice ended on %v after %d calls", err, calls)
	}
	if err := failed.Allow(); err != nil {
		t.Fatalf("one failed turn counted twice: %v", err)
	}
	failed.Failure(errLost)
	if err := failed.Allow(); !errors.Is(err, llm.ErrBreakerOpen) {
		t.Fatalf("the failed turn was not counted: %v", err)
	}
}

// After the cooldown the breaker admits a probe. The cooldown outlasts the retry's delay, so
// a probe whose first failure reopened the breaker would be refused its own retry.
func TestAProbeIsJudgedOnItsRetry(t *testing.T) {
	const cooldown = 1500 * time.Millisecond
	for name, tc := range map[string]struct {
		retry agenttest.FakeTurn
		open  bool
	}{
		"the retry succeeds": {agenttest.TextChunks("stop", "ciao"), false},
		"the retry fails":    {agenttest.FakeTurn{Err: errLost}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			breaker := llm.NewBreaker(2, cooldown)
			breaker.Failure(errLost)
			breaker.Failure(errLost)
			if err := breaker.Allow(); !errors.Is(err, llm.ErrBreakerOpen) {
				t.Fatalf("breaker before the cooldown: %v", err)
			}
			time.Sleep(cooldown + 50*time.Millisecond)
			answer, calls, err := breakerTurn(t, breaker, agenttest.FakeTurn{Err: errLost}, tc.retry)
			if calls != 2 || (err != nil) != tc.open {
				t.Fatalf("the probe ended on %q, %v after %d calls", answer, err, calls)
			}
			if tc.open {
				if err := breaker.Allow(); !errors.Is(err, llm.ErrBreakerOpen) {
					t.Fatalf("a probe that failed twice left the breaker closed: %v", err)
				}
				return
			}
			breaker.Failure(errLost)
			if err := breaker.Allow(); err != nil {
				t.Fatalf("the probe's answer did not reset the count: %v", err)
			}
		})
	}
}
