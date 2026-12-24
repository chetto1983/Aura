package anthropic

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/google/uuid"
)

// agentTurn runs one turn of the agent on client and returns its answer. onText is called for
// the text it streams.
func agentTurn(ctx context.Context, runDir string, client *Client, breaker *llm.Breaker, onText func()) (string, error) {
	cfg := testConfig()
	cfg.ContextWindow, cfg.TotalTimeoutSec = 200_000, 30
	budget, err := agent.NewBudget(agent.BudgetOptions{})
	if err != nil {
		return "", err
	}
	a := agent.NewLlmAgent(agent.LlmAgentConfig{
		Client: client, LLM: cfg, Registry: tools.NewRegistry(), RunDir: runDir, SessionID: uuid.Must(uuid.NewV7()).String(),
		UserTurns: []llm.Message{{Role: llm.RoleUser, Content: "hi"}}, Breaker: breaker,
	})
	answer := ""
	for ev, err := range a.Run(agent.InvocationContext{Ctx: ctx, RequestID: uuid.Must(uuid.NewV7()), Budget: budget}) {
		if err != nil {
			return "", err
		}
		if ev == nil || ev.LLMResponse == nil {
			continue
		}
		if ev.LLMResponse.FinishReason != "" {
			answer = ev.LLMResponse.Content
		} else if ev.LLMResponse.Content != "" {
			onText()
		}
	}
	return answer, nil
}

// Every identity's turns on this route share one connection and one breaker, so a lost
// connection fails them all in the same instant. That is one fault, not a provider outage.
func TestOneLostConnectionCostsNoTurnItsAnswer(t *testing.T) {
	for _, tc := range []struct {
		turns     int
		midStream bool
	}{{3, false}, {5, true}} {
		t.Run(fmt.Sprintf("%d turns, mid-stream %v", tc.turns, tc.midStream), func(t *testing.T) {
			t.Parallel()
			const answer = "the real answer"
			waiting := make(chan struct{}, 2*tc.turns)
			var dying atomic.Value
			client, relay := relayedClient(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if dying.CompareAndSwap(nil, r.RemoteAddr) || dying.Load() != r.RemoteAddr {
					writeEvents(w, textReply(answer)...)
					return
				}
				if tc.midStream {
					writeEvents(w, messageStart(10, 0, 0, "[]"), blockStart(0, `{"type":"text","text":""}`), delta(0, "text_delta", "text", "partial"))
				} else {
					waiting <- struct{}{}
				}
				<-r.Context().Done()
			})
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := call(ctx, client, "hi", nil); err != nil {
				t.Fatal(err)
			}
			breaker := llm.NewDefaultBreaker()
			runDir := t.TempDir()
			answers, errs := make([]string, tc.turns), make([]error, tc.turns)
			var wg sync.WaitGroup
			for i := range tc.turns {
				streaming := sync.OnceFunc(func() {
					if tc.midStream {
						waiting <- struct{}{}
					}
				})
				wg.Go(func() { answers[i], errs[i] = agentTurn(ctx, runDir, client, breaker, streaming) })
			}
			for range tc.turns {
				<-waiting
			}
			relay.wantConnections(t, 1)
			relay.silence()
			wg.Wait()
			for i := range tc.turns {
				if errs[i] != nil || answers[i] != answer {
					t.Errorf("turn %d answered %q, %v", i, answers[i], errs[i])
				}
			}
			if got, err := agentTurn(ctx, runDir, client, breaker, func() {}); err != nil || got != answer {
				t.Errorf("the next turn answered %q, %v", got, err)
			}
		})
	}
}
