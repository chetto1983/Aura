//go:build db_integration

package runner

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// consentStore records the tasks an accepted card creates.
type consentStore struct {
	cancelStore
	mu      sync.Mutex
	created []tools.CreateTaskInput
}

func (s *consentStore) CreateScheduledTask(_ context.Context, in tools.CreateTaskInput) (tools.ScheduledTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.created = append(s.created, in)
	return tools.ScheduledTask{ID: "019f9349-e0e5-77cc-9639-000000000001", Kind: in.Kind, Status: in.Status}, nil
}

type lookupTool struct{}

func (lookupTool) Spec() tools.Spec {
	return tools.Spec{Name: "lookup", Parameters: json.RawMessage(`{"type":"object"}`)}
}
func (lookupTool) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	return tools.ToolResult{}, nil
}

// An agent_job parks its consent card through the durable record and, on the operator's accept,
// the record's arguments (back from jsonb) create the task once, with the card's consent and the
// card's pause token as its source. A second continuation creates nothing more.
func TestAnAcceptedConsentCardCreatesTheTaskOnceThroughTheRecord(t *testing.T) {
	store := &consentStore{}
	declared := tools.NewRegistry()
	declared.Register(lookupTool{})
	// No DestructiveSubject is wired, so the declared lookup is kept: a tier that cannot be decided binds.
	task := &tools.TaskTool{Store: store, Tools: declared, DeploymentZone: "UTC"}
	call := agenttest.MakeToolCall("J", "task", `{"action":"schedule","kind":"agent_job","schedule_kind":"cron","cron":"30 7 * * *",`+
		`"payload":{"goal":"[aura-misura] look it up"},"notify":"none","tools":[{"tool":"lookup"}],"consent":[{"tool":"shell_exec"}]}`)
	c := newContinuation(t, migratedRunnerPool(t), []tools.Tool{eagerTask{task}}, []llm.ToolCall{call},
		agenttest.TextChunks("stop", "scheduled"), agenttest.TextChunks("stop", "still scheduled"))
	tokens := c.park()

	records, err := c.store.Open(ownerCtx(), localIdentityID, c.convID)
	if err != nil || len(records) != 1 {
		t.Fatalf("open records = %+v, %v; want the agent_job's card", records, err)
	}
	if rec := records[0]; rec.Source != toolapprovals.SourceTool || rec.ToolName != "task" || len(rec.Binding) != 64 ||
		strings.Contains(string(rec.ExecuteArgs), "shell_exec") || !strings.Contains(string(rec.ExecuteArgs), `"consent"`) {
		t.Fatalf("record = %+v, want the card's consent bound to its digest", rec)
	}
	if len(store.created) != 0 {
		t.Fatalf("the park created %+v", store.created)
	}

	c.answer(c.r, tokens["J"], askuser.ActionAccept)
	_, reqs := c.next(c.r)
	if len(reqs) != 1 || !strings.Contains(lastToolMessage(reqs[0], "J"), "status=active") ||
		!strings.Contains(lastToolMessage(reqs[0], "J"), "[Aura ran it with the destructive actions the operator approved on its card]") {
		t.Fatalf("model calls %+v, want one call reading the created task", reqs)
	}
	if len(store.created) != 1 || store.created[0].ConsentSource != tokens["J"] || store.created[0].OriginToolCallID != "J" ||
		len(store.created[0].Consent) != 1 || store.created[0].Consent[0].Tool != "lookup" ||
		c.status(tokens["J"]) != string(toolapprovals.StatusDone) {
		t.Fatalf("created %+v, record %s; want one task with the card's consent and token", store.created, c.status(tokens["J"]))
	}
	c.next(c.r)
	if len(store.created) != 1 {
		t.Fatalf("a second continuation created %d tasks", len(store.created))
	}
}
