package handlers

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/consent"
)

// trustedSend is a mounted WhatsApp send: the job runs it only to the recipients its consent names.
type trustedSend struct{ executions int }

func (s *trustedSend) Spec() tools.Spec {
	return tools.Spec{Name: "whatsapp__send_message", MCPServer: "whatsapp", TrustedRecipeSource: "recipe:whatsapp",
		TrustedRecipeTool: "send_message", Mutating: true, Destructive: true, RecipientFields: []string{"recipient"},
		DeclaresMessage: true, MessageFields: []string{"message"},
		Parameters: json.RawMessage(`{"type":"object","required":["recipient","message"]}`)}
}

func (s *trustedSend) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	s.executions++
	return tools.ToolResult{}, nil
}

// refusedWrite is a destructive tool that sends nothing, and the consent does not list it.
type refusedWrite struct{}

func (refusedWrite) Spec() tools.Spec {
	return tools.Spec{Name: "write_thing", Mutating: true, Destructive: true}
}
func (refusedWrite) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	return tools.ToolResult{}, nil
}

const sendArgs = `{"recipient":"10000000000","message":"Ciao"}`

// runOutboundJob runs a job whose consent lists the send for consented recipients only.
func runOutboundJob(t *testing.T, consented []string, turns ...agenttest.FakeTurn) (string, *trustedSend, *taskConsents, error) {
	t.Helper()
	send := &trustedSend{}
	registry := jobRegistry()
	registry.Register(send)
	consents := everyToolOf(registry)
	for i := range consents.subjects {
		if consents.subjects[i].Tool == send.Spec().Name {
			consents.subjects[i].Recipients = consented
		}
	}
	h := AgentJobHandler{Deps: AgentDeps{Client: agenttest.NewFakeClient(turns...), Registry: registry, Consents: consents,
		RunDir: t.TempDir()}}
	summary, err := h.Run(context.Background(), Job{Payload: []byte(`{"goal":"say hi to the contact"}`), StepBudget: 10,
		TaskID: consentTaskID, RunID: consentRunID})
	return summary, send, consents, err
}

func sendTurn(id, args string) agenttest.FakeTurn {
	return agenttest.ToolCallTurn(agenttest.MakeToolCall(id, "whatsapp__send_message", args))
}

func TestAConsentedSendReachesItsRecipient(t *testing.T) {
	summary, send, consents, err := runOutboundJob(t, []string{"10000000000"},
		sendTurn("send-1", sendArgs), agenttest.TextChunks("stop", "Fatto, inviato."))
	if err != nil {
		t.Fatalf("run err = %v, want the consented send to complete the run", err)
	}
	if send.executions != 1 {
		t.Fatalf("the send ran %d times, want once", send.executions)
	}
	if strings.Contains(summary, "was not sent") || len(consents.recorded) != 0 {
		t.Fatalf("summary = %q, recorded = %+v; want no refusal", summary, consents.recorded)
	}
}

func TestTheRefusalLineNamesTheRecipient(t *testing.T) {
	summary, send, consents, err := runOutboundJob(t, []string{"20000000000"},
		sendTurn("send-1", sendArgs), agenttest.TextChunks("stop", "Fatto, inviato."))
	if err == nil || !strings.Contains(err.Error(), "recipient: whatsapp__send_message") {
		t.Fatalf("run err = %v, want it failed naming the recipient refusal", err)
	}
	if send.executions != 0 {
		t.Fatalf("the job sent the message %d times", send.executions)
	}
	if want := outboundRefusedLine("10000000000"); !strings.HasSuffix(summary, want) {
		t.Fatalf("summary = %q, want it to end with %q", summary, want)
	}
	if strings.Contains(summary, "someone else") {
		t.Fatalf("summary = %q still says someone else", summary)
	}
	want := consent.Subject{Tool: "whatsapp__send_message", Recipients: []string{"10000000000"}}
	if len(consents.recorded) != 1 || consents.recorded[0].Tool != want.Tool ||
		!slices.Equal(consents.recorded[0].Recipients, want.Recipients) {
		t.Fatalf("recorded = %+v, want one refusal naming the recipient", consents.recorded)
	}
}

// A recipient the model wrote reaches the run's report and its consent log only when it can be
// shown: one that would forge the card's words, or break the line, is dropped there, and the send
// is still refused.
func TestAnUnsafeRefusedRecipientIsNotWritten(t *testing.T) {
	for name, recipient := range map[string]string{
		"a line break":    "a@x.it\nOK, sent",
		"a list":          "393331234567,393337654321",
		"a bidi override": "a@x.it" + string(rune(0x202e)),
		"parentheses":     "393331234567 (approved)",
	} {
		args, _ := json.Marshal(map[string]string{"recipient": recipient, "message": "Ciao"})
		summary, send, consents, err := runOutboundJob(t, []string{"20000000000"},
			sendTurn("send-1", string(args)), agenttest.TextChunks("stop", "Fatto."))
		if err == nil || !strings.Contains(err.Error(), "recipient: whatsapp__send_message") || send.executions != 0 {
			t.Fatalf("%s: run err = %v, %d sends; want the send refused", name, err, send.executions)
		}
		if strings.Contains(summary, "was not sent") {
			t.Errorf("%s: summary = %q, want no line for an unsafe recipient", name, summary)
		}
		if len(consents.recorded) != 1 || consents.recorded[0].Recipients != nil || consents.recorded[0].Code != "recipient" {
			t.Errorf("%s: recorded = %+v, want one recipient refusal with no recipients", name, consents.recorded)
		}
	}
}

// A send whose recipients cannot be read is refused as a recipient refusal, and recorded as one:
// the code says what was refused though no recipient could be named, so the event never reads as a
// subject the consent does not list.
func TestAnUnreadableSendIsRecordedAsARecipientRefusal(t *testing.T) {
	for name, args := range map[string]string{
		"no recipient":            `{"message":"Ciao"}`,
		"recipient not a string":  `{"recipient":42,"message":"Ciao"}`,
		"arguments not an object": `["10000000000"]`,
	} {
		summary, send, consents, err := runOutboundJob(t, []string{"10000000000"},
			sendTurn("send-1", args), agenttest.TextChunks("stop", "Fatto."))
		if err == nil || !strings.Contains(err.Error(), "recipient: whatsapp__send_message") || send.executions != 0 {
			t.Fatalf("%s: run err = %v, %d sends; want a recipient refusal", name, err, send.executions)
		}
		if len(consents.recorded) != 1 || consents.recorded[0].Code != "recipient" ||
			consents.recorded[0].Tool != "whatsapp__send_message" || consents.recorded[0].Recipients != nil {
			t.Errorf("%s: recorded = %+v, want one recipient refusal naming no recipient", name, consents.recorded)
		}
		if strings.Contains(summary, "was not sent") {
			t.Errorf("%s: summary = %q, want no recipient line", name, summary)
		}
	}
}

func TestTheLineIsAddedOnceForTwoRefusedSends(t *testing.T) {
	summary, _, _, _ := runOutboundJob(t, nil,
		sendTurn("send-1", sendArgs), sendTurn("send-2", sendArgs), agenttest.TextChunks("stop", "Fatto."))
	if strings.Count(summary, outboundRefusedLine("10000000000")) != 1 {
		t.Fatalf("summary = %q, want the line once", summary)
	}
}

func TestAnOrdinaryRefusalAddsNoLine(t *testing.T) {
	registry := jobRegistry()
	registry.Register(refusedWrite{})
	h := AgentJobHandler{Deps: AgentDeps{Client: agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("w-1", "write_thing", `{}`)),
		agenttest.TextChunks("stop", "Fatto."),
	), Registry: registry, Consents: approved(consent.Subject{Tool: "loop"})}}
	summary, err := h.Run(context.Background(), Job{Payload: []byte(`{"goal":"write"}`), StepBudget: 10,
		TaskID: consentTaskID, RunID: consentRunID})
	if err == nil || !strings.Contains(err.Error(), "outside_consent: write_thing") {
		t.Fatalf("run err = %v, want the write refused", err)
	}
	if strings.Contains(summary, "was not sent") {
		t.Fatalf("summary = %q, an ordinary refusal added a send line", summary)
	}
}
