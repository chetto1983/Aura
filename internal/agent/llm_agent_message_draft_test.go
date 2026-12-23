package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
)

type draftSpyTool struct {
	spec       tools.Spec
	calls      int
	args       json.RawMessage
	unobserved bool
}

func (s *draftSpyTool) Spec() tools.Spec { return s.spec }
func (s *draftSpyTool) Execute(ctx context.Context, args json.RawMessage) (tools.ToolResult, error) {
	s.calls++
	s.args = args
	s.unobserved = tools.IsUnobservedDispatch(ctx)
	return tools.ToolResult{}, nil
}

func TestMessageDraftSendFailsClosedWithoutReview(t *testing.T) {
	_, tool := reviewedWhatsAppClaim(t)
	agent := &LlmAgent{}
	_, err := agent.execTool(context.Background(), tool, true, json.RawMessage(`{"recipient":"12345","message":"Hi"}`))
	if err == nil || tool.calls != 0 {
		t.Fatal("unreviewed message reached transport")
	}
	tool.spec.TrustedRecipeSource = ""
	if _, outbound := messagedrafts.TrustedOutboundTarget(tool.Spec()); outbound {
		t.Fatal("untrusted server impersonated a managed send")
	}
}

type failingTool struct{ spec tools.Spec }

func (f failingTool) Spec() tools.Spec { return f.spec }
func (failingTool) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	return tools.ToolResult{}, errors.New("transport failed after send")
}

// Only a failure that stopped the call before Execute is marked as not executed: that is the
// difference between "the message was not sent" and "delivery is uncertain".
func TestExecToolMarksOnlyFailuresBeforeExecute(t *testing.T) {
	_, tool := reviewedWhatsAppClaim(t)
	_, err := (&LlmAgent{}).execTool(t.Context(), tool, true, json.RawMessage(`{"recipient":"12345","message":"Hi"}`))
	var denied *gateway.ErrDenied
	if !errors.Is(err, ErrToolNotExecuted) || !errors.As(err, &denied) || tool.calls != 0 {
		t.Fatalf("unreviewed send: err = %v, calls = %d; want a denial marked not executed", err, tool.calls)
	}
	_, err = (&LlmAgent{}).execTool(t.Context(), failingTool{spec: tools.Spec{Name: "read_thing"}}, false, json.RawMessage(`{}`))
	if err == nil || errors.Is(err, ErrToolNotExecuted) {
		t.Fatalf("failure inside Execute: err = %v; want it unmarked", err)
	}
}

const reviewOwner = "11111111-1111-4111-8111-111111111111"

// reviewedWhatsAppClaim builds the claim a message task hands the agent at its time, after the
// operator edited the recipient and the text, with the spy tool it targets.
func reviewedWhatsAppClaim(t *testing.T) (messagedrafts.Draft, *draftSpyTool) {
	t.Helper()
	target := messagedrafts.Target{Recipe: "recipe:whatsapp", Tool: "send_message"}
	original := json.RawMessage(`{"recipient":"12345","message":"Original"}`)
	effective, err := messagedrafts.MergeApprovedArgs(target, original, json.RawMessage(`{"recipient":"67890","message":"Edited"}`))
	if err != nil {
		t.Fatal(err)
	}
	fingerprint, err := messagedrafts.Fingerprint(target, effective)
	if err != nil {
		t.Fatal(err)
	}
	claim := messagedrafts.Draft{
		ID: "22222222-2222-4222-8222-222222222222", IdentityID: reviewOwner,
		ConversationID: "thread-one", ToolCallID: "call-one", Target: target,
		RegisteredToolName: "wa__send_message", Status: messagedrafts.StatusDispatching,
		EffectiveArgs: effective, EffectiveFingerprint: fingerprint,
	}
	// The mounted send: what its server declares, and the operation metadata
	// mcptools.applyMCPOperationMetadata gives every mutating MCP tool.
	tool := &draftSpyTool{spec: tools.Spec{
		Name: claim.RegisteredToolName, TrustedRecipeSource: target.Recipe, TrustedRecipeTool: target.Tool,
		Destructive: true, RecipientFields: []string{"recipient"}, DeclaresMessage: true, MessageFields: []string{"message"},
		Mutating: true, OperationScope: tools.OperationScopeMCP,
		OperationNormalizer: tools.OperationNormalizerCanonical, ReplayPolicy: tools.ReplayToolResult,
	}}
	return claim, tool
}

func TestExecuteReviewedMessageDispatchesApprovedEdits(t *testing.T) {
	claim, tool := reviewedWhatsAppClaim(t)
	if _, err := ExecuteReviewedMessage(identityctx.WithIdentityID(t.Context(), reviewOwner), tool, nil, claim, "", 0); err != nil {
		t.Fatal(err)
	}
	if tool.calls != 1 || !bytes.Equal(tool.args, claim.EffectiveArgs) {
		t.Fatal("reviewed dispatch did not execute the exact edited arguments once")
	}
}

// No Runner reads a reviewed send's events: the scheduled fire dispatches outside a turn. Measured on the lab VM on 2026-11-12: all six of
// the day's reviewed sends kept their `start` row with no `end`, and the reconciler stamped the
// delivered ones "crash-orphaned" errors. The gateway closes the row only for an unobserved
// dispatch.
func TestAReviewedSendIsAnUnobservedDispatch(t *testing.T) {
	claim, tool := reviewedWhatsAppClaim(t)
	if _, err := ExecuteReviewedMessage(identityctx.WithIdentityID(t.Context(), reviewOwner), tool, nil, claim, "", 0); err != nil {
		t.Fatal(err)
	}
	if !tool.unobserved {
		t.Fatal("a reviewed send ran as an observed dispatch, so nothing writes its ledger end row")
	}
}
