package runner

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/steer/steertest"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// searchStub answers each web_search with the next page of its list. onRun acts during a search.
type searchStub struct {
	pages []string
	onRun func()
}

func (*searchStub) Spec() tools.Spec {
	return tools.Spec{Name: "web_search", Summary: "search", Description: "search", Parameters: json.RawMessage(`{"type":"object"}`)}
}

func (s *searchStub) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	page := s.pages[0]
	s.pages = s.pages[1:]
	if s.onRun != nil {
		s.onRun()
	}
	return tools.ToolResult{Preview: foundPage(page)}, nil
}

func foundPage(name string) string {
	return `{"results":[{"title":"` + name + `","url":"https://` + name + `.test/"}]}`
}

func searchRound(id string) agenttest.FakeTurn {
	return agenttest.ToolCallTurn(agenttest.MakeToolCall(id, "web_search", `{"query":"q"}`))
}

const rememberedFact = "Davide lives in Caraglio"

// newSearchRunner is a runner that searches and remembers something of the person, so every
// request carries the memory block, a user message nobody wrote.
func newSearchRunner(t *testing.T, pages []string, rounds ...agenttest.FakeTurn) (*Runner, *agenttest.FakeClient, *searchStub, string) {
	t.Helper()
	client := agenttest.NewFakeClient(rounds...)
	r, _, _ := newTestRunner(t, client)
	r.memoryContext = &memoryContextFake{content: rememberedFact}
	search := &searchStub{pages: pages}
	r.registry.Register(search)
	convID := newConvID(t)
	mustCreate(t, r, convID)
	return r, client, search, convID
}

func wantModelReads(t *testing.T, client *agenttest.FakeClient, sources ...string) {
	t.Helper()
	var all strings.Builder
	for _, m := range client.LastRequest().Messages {
		all.WriteString(m.Content + "\n")
	}
	if !strings.Contains(all.String(), rememberedFact) {
		t.Fatal("the request carries no memory block: this test proves nothing")
	}
	var got []string
	for line := range strings.Lines(all.String()) {
		if strings.HasPrefix(line, "[") && strings.Contains(line, ".test/") {
			got = append(got, strings.TrimSpace(line))
		}
	}
	if !slices.Equal(got, sources) {
		t.Fatalf("the model reads the sources %q, want %q", got, sources)
	}
}

func TestAnAnsweredQuestionKeepsTheTurnsSources(t *testing.T) {
	r, client, _, convID := newSearchRunner(t, []string{"a", "b"},
		searchRound("s1"), agenttest.ToolCallTurn(askUserCall("ask", "Which year?", "clarification")),
		searchRound("s2"), agenttest.ToolCallTurn(textResponseCall("end", "So [2].")))
	ctx := context.Background()
	if _, err := drain(r.Turn(ctx, convID, new("find it"))); err != nil {
		t.Fatalf("turn: %v", err)
	}
	pending, err := r.PendingFor(ctx, convID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %d, err %v; want one question", len(pending), err)
	}
	if _, err := r.SubmitAnswers(ctx, map[string]ResponseInput{
		pending[0].Token: {Action: askuser.ActionAccept, Content: "2026"},
	}); err != nil {
		t.Fatalf("answer: %v", err)
	}
	if _, err := drain(r.Turn(ctx, convID, nil)); err != nil {
		t.Fatalf("resume: %v", err)
	}
	wantModelReads(t, client, "[1] a — https://a.test/", "[2] b — https://b.test/")
}

func TestAnApprovedCallKeepsTheTurnsSources(t *testing.T) {
	h := newOpenHarness(t)
	h.r.memoryContext = &memoryContextFake{content: rememberedFact}
	calls, err := json.Marshal([]llm.ToolCall{
		agenttest.MakeToolCall("A", "web_search", `{"query":"q"}`), agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs),
	})
	if err != nil {
		t.Fatal(err)
	}
	h.conv.turns[h.convID][1].ToolCalls = calls
	h.conv.turns[h.convID][2].Content = foundPage("a")
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())

	if _, err := drain(h.r.Turn(ownedCtx(), h.convID, nil)); err != nil {
		t.Fatalf("resume: %v", err)
	}
	wantModelReads(t, h.client, "[1] a — https://a.test/")
}

func TestABackgroundWakeKeepsTheTurnsSources(t *testing.T) {
	r, client, _, convID := newSearchRunner(t, []string{"a", "b"},
		searchRound("s1"), agenttest.ToolCallTurn(textResponseCall("end", "So [1].")),
		searchRound("s2"), agenttest.ToolCallTurn(textResponseCall("end2", "And [2].")))
	inbox := steertest.New(steer.Config{Max: 8, MaxBytes: 16384})
	r.steer = inbox
	ctx := context.Background()
	if _, err := drain(r.Turn(ctx, convID, new("find it"))); err != nil {
		t.Fatalf("turn: %v", err)
	}
	if _, err := drain(r.WakeWithSteer(ctx, convID, inbox, steer.SourceShell, "Background shell sh-1 completed.")); err != nil {
		t.Fatalf("wake: %v", err)
	}
	wantModelReads(t, client, "[1] a — https://a.test/", "[2] b — https://b.test/")
}

// The person writes twice while Aura searches, then she stops to ask: the answer resumes a turn
// whose rows hold two user messages after a tool result.
func TestAResumeAfterMessagesDuringTheWorkKeepsTheSources(t *testing.T) {
	r, client, search, convID := newSearchRunner(t, []string{"a", "b"},
		searchRound("s1"), agenttest.ToolCallTurn(askUserCall("ask", "Which year?", "clarification")),
		searchRound("s2"), agenttest.ToolCallTurn(textResponseCall("end", "So [2].")))
	inbox := steertest.New(steer.Config{Max: 8, MaxBytes: 16384})
	r.steer = inbox
	search.onRun = func() {
		search.onRun = nil
		for _, text := range []string{"only this year", "in Italian"} {
			if err := inbox.Push(convID, "cockpit", text); err != nil {
				t.Errorf("push: %v", err)
			}
		}
	}
	ctx := context.Background()
	if _, err := drain(r.Turn(ctx, convID, new("find it"))); err != nil {
		t.Fatalf("turn: %v", err)
	}
	pending, err := r.PendingFor(ctx, convID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %d, err %v; want one question", len(pending), err)
	}
	if _, err := r.SubmitAnswers(ctx, map[string]ResponseInput{
		pending[0].Token: {Action: askuser.ActionAccept, Content: "2026"},
	}); err != nil {
		t.Fatalf("answer: %v", err)
	}
	if _, err := drain(r.Turn(ctx, convID, nil)); err != nil {
		t.Fatalf("resume: %v", err)
	}
	wantModelReads(t, client, "[1] a — https://a.test/", "[2] b — https://b.test/")
}

func TestANewQuestionStartsItsOwnSources(t *testing.T) {
	r, client, _, convID := newSearchRunner(t, []string{"a", "b"},
		searchRound("s1"), agenttest.ToolCallTurn(textResponseCall("end", "So [1].")),
		searchRound("s2"), agenttest.ToolCallTurn(textResponseCall("end2", "And [1].")))
	for _, question := range []string{"find it", "now the other"} {
		if _, err := drain(r.Turn(context.Background(), convID, &question)); err != nil {
			t.Fatalf("turn: %v", err)
		}
	}
	wantModelReads(t, client, "[1] b — https://b.test/")
}
