package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
)

// taskConsents is a task's consent as the store would serve it, and the refusals a run records.
type taskConsents struct {
	subjects  []consent.Subject
	loadErr   error
	recordErr error

	mu       sync.Mutex
	loaded   []string
	recorded []ConsentRefusal
	runs     []string
}

func (c *taskConsents) TaskConsent(_ context.Context, taskID string) ([]consent.Subject, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loaded = append(c.loaded, taskID)
	return c.subjects, c.loadErr
}

func (c *taskConsents) RecordRefusals(_ context.Context, taskID, runID string, refused []ConsentRefusal) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.runs = append(c.runs, taskID+"/"+runID)
	c.recorded = append(c.recorded, refused...)
	return c.recordErr
}

// approved is a consent of exactly these subjects.
func approved(subjects ...consent.Subject) *taskConsents { return &taskConsents{subjects: subjects} }

// everyToolOf is a consent listing every tool of reg by name: the fixture of a test that is not
// about the consent, whose tools take no action.
func everyToolOf(reg *tools.Registry) *taskConsents {
	c := &taskConsents{}
	for _, tool := range reg.All() {
		c.subjects = append(c.subjects, consent.Subject{Tool: tool.Spec().Name})
	}
	return c
}

// calendarDelete is a mounted destructive call the consent of the tests below does not list: a run's
// consent binds only destructive calls.
type calendarDelete struct{ executions int }

func (*calendarDelete) Spec() tools.Spec {
	return tools.Spec{Name: "calendar__delete_email", MCPServer: "calendar", Parameters: json.RawMessage(`{"type":"object"}`),
		Mutating: true, Destructive: true, TrustedRecipeSource: "recipe:calendar", TrustedRecipeTool: "delete_email"}
}

func (c *calendarDelete) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	c.executions++
	return tools.ToolResult{Preview: "deleted"}, nil
}

const consentTaskID, consentRunID = "33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444"

func consentJob() Job {
	return Job{TaskID: consentTaskID, RunID: consentRunID, Payload: []byte(`{"goal":"read my calendar"}`), StepBudget: 6,
		OriginConversationID: "11111111-1111-1111-1111-111111111111"}
}

func TestAConsentLoadErrorFailsTheRun(t *testing.T) {
	t.Parallel()
	for name, consents := range map[string]TaskConsents{
		"load error":       &taskConsents{loadErr: errors.New("database unreachable")},
		"no consent store": nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client := agenttest.NewFakeClient(loopTurns(1)...)
			h := AgentJobHandler{Deps: AgentDeps{Client: client, Registry: jobRegistry(), Consents: consents}}
			_, err := h.Run(context.Background(), consentJob())
			if err == nil || !strings.Contains(err.Error(), "consent") {
				t.Errorf("Run err = %v, want a consent failure", err)
			}
			if n := client.CallCount(); n != 0 {
				t.Errorf("the model was called %d times before the consent was read", n)
			}
		})
	}
}

func TestARunWithARefusedCallSettlesFailed(t *testing.T) {
	t.Parallel()
	gateways := map[string]*gateway.Gateway{
		"nil gateway": nil,
		"dev":         gateway.New(config.ProfileDev, &ledgerStore{}),
		"hardened":    gateway.New(config.ProfileSingleUserHardened, &ledgerStore{}),
	}
	for name, g := range gateways {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			calendar := &calendarDelete{}
			registry := jobRegistry()
			registry.Register(calendar)
			consents := approved(consent.Subject{Tool: "loop"})
			client := agenttest.NewFakeClient(
				agenttest.ToolCallTurn(agenttest.MakeToolCall("c1", "loop", `{"n":1}`)),
				agenttest.ToolCallTurn(agenttest.MakeToolCall("c2", "calendar__delete_email", `{}`)),
				agenttest.TextChunks("stop", "I could not delete the mail."),
			)
			h := AgentJobHandler{Deps: AgentDeps{Client: client, Registry: registry, Gateway: g, Consents: consents}}
			ctx := identityctx.WithIdentityID(context.Background(), messageOwner)
			summary, err := h.Run(ctx, consentJob())
			if _, ok := errors.AsType[refusedCallsError](err); !ok || !strings.Contains(err.Error(), "outside_consent: calendar__delete_email") {
				t.Fatalf("Run err = %v, want the run failed naming outside_consent: calendar__delete_email", err)
			}
			if calendar.executions != 0 {
				t.Fatal("the call outside the consent ran")
			}
			if !strings.Contains(summary, "I could not delete the mail.") {
				t.Errorf("summary = %q, want the model's own words kept", summary)
			}
			consents.mu.Lock()
			defer consents.mu.Unlock()
			if len(consents.recorded) != 1 || consents.recorded[0].Tool != "calendar__delete_email" ||
				len(consents.runs) != 1 || consents.runs[0] != consentTaskID+"/"+consentRunID {
				t.Fatalf("recorded = %+v for %v, want one refused calendar__delete_email for this run", consents.recorded, consents.runs)
			}
			if len(consents.loaded) != 1 || consents.loaded[0] != consentTaskID {
				t.Fatalf("consent loaded for %v, want the job's task once", consents.loaded)
			}
		})
	}
}

// calendarRead is a mounted read: the consent does not bind it, so a run calls it unlisted.
type calendarRead struct{ executions int }

func (*calendarRead) Spec() tools.Spec {
	return tools.Spec{Name: "calendar__get_calendar_events", MCPServer: "calendar", Parameters: json.RawMessage(`{"type":"object"}`),
		TrustedRecipeSource: "recipe:calendar", TrustedRecipeTool: "get_calendar_events"}
}

func (c *calendarRead) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	c.executions++
	return tools.ToolResult{Preview: "no events"}, nil
}

// The 2026-12-03 VM case: a run read the operator's own calendar and was refused. A call that is
// not destructive runs under an empty consent, on every profile, and the run completes.
func TestARunReadsWhatItsConsentDoesNotList(t *testing.T) {
	t.Parallel()
	for name, g := range map[string]*gateway.Gateway{
		"dev":      gateway.New(config.ProfileDev, &ledgerStore{}),
		"hardened": gateway.New(config.ProfileSingleUserHardened, &ledgerStore{}),
	} {
		calendar := &calendarRead{}
		registry := jobRegistry()
		registry.Register(calendar)
		consents := approved()
		client := agenttest.NewFakeClient(
			agenttest.ToolCallTurn(agenttest.MakeToolCall("r1", "calendar__get_calendar_events", `{}`)),
			agenttest.TextChunks("stop", "No events today."),
		)
		h := AgentJobHandler{Deps: AgentDeps{Client: client, Registry: registry, Gateway: g, Consents: consents}}
		summary, err := h.Run(identityctx.WithIdentityID(context.Background(), messageOwner), consentJob())
		if err != nil || calendar.executions != 1 || len(consents.recorded) != 0 || !strings.Contains(summary, "No events today.") {
			t.Fatalf("%s: Run = %q, %v after %d reads, recorded %+v; want the read run and the run completed",
				name, summary, err, calendar.executions, consents.recorded)
		}
	}
}

// A multiplexed tool's refusal names its action, as its consent subject does.
func TestARefusedMultiplexedCallNamesItsAction(t *testing.T) {
	t.Parallel()
	registry := tools.NewRegistry()
	registry.Register(&scheduledMutationTool{})
	consents := approved(consent.Subject{Tool: "skill_manage", Action: "restore"})
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("d1", "skill_manage", `{"action":"delete","name":"x"}`)),
		agenttest.TextChunks("stop", "Not deleted."),
	)
	h := AgentJobHandler{Deps: AgentDeps{Client: client, Registry: registry, Consents: consents}}
	_, err := h.Run(context.Background(), consentJob())
	if err == nil || !strings.Contains(err.Error(), "outside_consent: skill_manage delete") {
		t.Fatalf("Run err = %v, want outside_consent: skill_manage delete", err)
	}
	if len(consents.recorded) != 1 || consents.recorded[0].Tool != "skill_manage" || consents.recorded[0].Action != "delete" ||
		consents.recorded[0].Code != gateway.RefusalOutsideConsent {
		t.Fatalf("recorded = %+v, want skill_manage delete", consents.recorded)
	}
}

// A refusal followed by a model outage is reported, never re-armed: the retry would fire a run
// that is already known to reach outside its consent.
func TestARefusedCallIsNotRetriedAsTransient(t *testing.T) {
	t.Parallel()
	registry := jobRegistry()
	registry.Register(&calendarDelete{})
	bad := &openai_compat.HTTPError{StatusCode: 502}
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("c1", "calendar__delete_email", `{}`)),
		agenttest.FakeTurn{Err: bad}, agenttest.FakeTurn{Err: bad},
	)
	h := AgentJobHandler{Deps: AgentDeps{Client: client, Registry: registry, Consents: approved(consent.Subject{Tool: "loop"})}}
	_, err := h.Run(context.Background(), consentJob())
	if err == nil || isRetryableBeforeEffects(err) {
		t.Fatalf("Run err = %v, want a failure that is not retried", err)
	}
	if !strings.Contains(err.Error(), "outside_consent: calendar__delete_email") || !strings.Contains(err.Error(), "502") {
		t.Fatalf("Run err = %q, want the refusal and the outage both named", err)
	}
}

// The run fails naming its refusals even when their record cannot be written.
func TestAnUnrecordedRefusalStillFailsTheRun(t *testing.T) {
	t.Parallel()
	registry := jobRegistry()
	registry.Register(&calendarDelete{})
	consents := approved()
	consents.recordErr = errors.New("database unreachable")
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("c1", "calendar__delete_email", `{}`)),
		agenttest.TextChunks("stop", "done"),
	)
	h := AgentJobHandler{Deps: AgentDeps{Client: client, Registry: registry, Consents: consents}}
	if _, err := h.Run(context.Background(), consentJob()); err == nil || !strings.Contains(err.Error(), "outside_consent") {
		t.Fatalf("Run err = %v, want the refusal", err)
	}
}

// An empty consent refuses every destructive call but still lets the run answer and ask: the final answer
// and ask_user never reach the gateway.
func TestAnEmptyConsentStillAnswersAndAutoRejects(t *testing.T) {
	t.Parallel()
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("ask-1", "ask_user", `{"question":"continue?","kind":"approval"}`)),
		agenttest.ToolCallTurn(agenttest.MakeToolCall("final", "text_response", `{"text":"nothing to do"}`)),
	)
	consents := approved()
	h := AgentJobHandler{Deps: AgentDeps{Client: client, Registry: jobRegistry(), Consents: consents,
		Gateway: gateway.New(config.ProfileSingleUserHardened, &ledgerStore{})}}
	summary, err := h.Run(context.Background(), consentJob())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(summary, autoRejectMarker) || !strings.Contains(summary, "nothing to do") {
		t.Fatalf("summary = %q, want the auto-reject and the answer", summary)
	}
	if len(consents.recorded) != 0 {
		t.Fatalf("recorded %+v, want no refusal", consents.recorded)
	}
}

// jobConsent lists every tool of jobRegistry.
func jobConsent() *taskConsents { return everyToolOf(jobRegistry()) }
