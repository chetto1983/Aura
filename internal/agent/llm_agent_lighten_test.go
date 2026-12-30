package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/google/uuid"
)

const lightenPageBytes = 9_000

type pageTool struct{}

func (pageTool) Spec() tools.Spec {
	return tools.Spec{Name: "page", Summary: "read", Description: "read", Parameters: json.RawMessage(`{"type":"object"}`)}
}

func (pageTool) Execute(ctx context.Context, _ json.RawMessage) (tools.ToolResult, error) {
	return tools.NewResult(ctx, strings.Repeat("page words ", lightenPageBytes/11))
}

// manyPagesClient asks for one page more at each round, then answers.
type manyPagesClient struct {
	pages    int
	perToken float64 // bytes a token of these pages
	largest  int
	requests []llm.Request
}

func (c *manyPagesClient) Stream(_ context.Context, req llm.Request) (<-chan llm.Chunk, error) {
	c.requests = append(c.requests, req)
	size := 0
	for _, m := range req.Messages {
		size += len(m.Content)
	}
	c.largest = max(c.largest, size)
	ch := make(chan llm.Chunk, 3)
	if n := len(c.requests); n <= c.pages {
		call := llm.ToolCall{ID: fmt.Sprintf("call-%d", n), Type: "function"}
		call.Function.Name, call.Function.Arguments = "page", fmt.Sprintf(`{"n":%d}`, n)
		ch <- llm.Chunk{ToolCall: &call}
	} else {
		ch <- llm.Chunk{Text: "the report"}
	}
	ch <- llm.Chunk{Usage: &llm.Usage{PromptTokens: int(float64(size) / c.perToken), CompletionTokens: 1}}
	ch <- llm.Chunk{FinishReason: "stop"}
	close(ch)
	return ch, nil
}

func readThePages(t *testing.T, client *manyPagesClient) (answer string) {
	t.Helper()
	registry := tools.NewRegistry()
	registry.Register(pageTool{})
	steps, seconds := 60, 300
	budget, err := NewBudget(BudgetOptions{MaxSteps: &steps, MaxWallclockSec: &seconds})
	if err != nil {
		t.Fatal(err)
	}
	a := NewLlmAgent(LlmAgentConfig{
		Client: client, Registry: registry, RunDir: t.TempDir(), SessionID: "long-run", PreviewCap: 30_000,
		LLM:       llm.Config{Model: "m", ContextWindow: 60_000, MaxOutputTokens: 20_000, TotalTimeoutSec: 30},
		UserTurns: []llm.Message{{Role: llm.RoleUser, Content: "read them all"}},
	})
	for ev, err := range a.Run(InvocationContext{Ctx: context.Background(), RequestID: uuid.New(), Budget: budget}) {
		if err != nil {
			t.Fatalf("after %d requests: %v", len(client.requests), err)
		}
		if ev != nil && ev.LLMResponse != nil && ev.LLMResponse.Content != "" {
			answer = ev.LLMResponse.Content
		}
	}
	return answer
}

// TestALongRunIsLightenedInsteadOfFillingTheWindow: forty pages are three times what the window holds. On
// the lab VM (2026-12-30) a worker died on them, and started over.
func TestALongRunIsLightenedInsteadOfFillingTheWindow(t *testing.T) {
	client := &manyPagesClient{pages: 40, perToken: 3}
	answer := readThePages(t, client)
	if answer != "the report" || len(client.requests) != client.pages+1 {
		t.Fatalf("answer %q after %d requests, want the report after %d", answer, len(client.requests), client.pages+1)
	}
	if limit := 40_000 * 3; client.largest > limit {
		t.Fatalf("the largest request carried %d bytes, over the window's %d", client.largest, limit)
	}
	whole, pointers := 0, 0
	for _, m := range client.requests[len(client.requests)-1].Messages {
		switch {
		case m.Role != llm.RoleTool:
		case len(m.Content) > lightenPageBytes/2:
			whole++
		case strings.Contains(m.Content, "read_tool_output(tool_call_id="):
			pointers++
		}
	}
	if whole+pointers != client.pages || whole < 4 || pointers < 20 {
		t.Fatalf("%d whole pages and %d pointers in the last request", whole, pointers)
	}
}

// TestLighteningIsRare: each time the history is rewritten the provider reads it all again at full price.
// Pages full of addresses are 1.5 bytes a token, and freeing too little rewrote it at every round (lab VM,
// 2026-12-30).
func TestLighteningIsRare(t *testing.T) {
	client := &manyPagesClient{pages: 40, perToken: 1.5}
	if answer := readThePages(t, client); answer != "the report" {
		t.Fatalf("answer %q after %d requests", answer, len(client.requests))
	}
	rewrites := 0
	for i := 1; i < len(client.requests); i++ {
		before, after := client.requests[i-1].Messages, client.requests[i].Messages
		for k := range before {
			if before[k].Role == llm.RoleTool && before[k].Content != after[k].Content {
				rewrites++
				break
			}
		}
	}
	// This window holds five of these pages: freeing three quarters of it lasts more than two rounds.
	if rewrites == 0 || rewrites > client.pages/2 {
		t.Fatalf("the history was rewritten %d times in %d rounds", rewrites, client.pages)
	}
}
