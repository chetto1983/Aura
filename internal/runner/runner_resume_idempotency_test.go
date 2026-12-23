package runner

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
)

// SubmitAnswer hands the resume transaction the context the ingress stamped, its operation
// included. Nothing on the resume path reads the operation today (the resume hook that did is
// gone), so this pins only the propagation: a context swapped for a fresh one fails it.
func TestSubmitAnswerCarriesTheOperationIntoTheResumeTransaction(t *testing.T) {
	t.Parallel()

	r, _, pauses := newTestRunner(t, agenttest.NewFakeClient())
	convID := newConvID(t)
	mustCreate(t, r, convID)
	const token = "resume-token"
	resumeContext, err := ResumeContextWithDecisionPolicy(json.RawMessage(`{"type":"test"}`), allResumeDecisions())
	if err != nil {
		t.Fatal(err)
	}
	if err := pauses.Insert(context.Background(), askuser.InsertParams{
		Token:          token,
		ConversationID: convID,
		Kind:           "approval",
		Question:       "approve?",
		ToolCallID:     "call-1",
		ResumeContext:  resumeContext,
	}); err != nil {
		t.Fatal(err)
	}
	fingerprint, err := idempotency.FingerprintTyped(struct {
		Token  string `json:"token"`
		Action string `json:"action"`
	}{Token: token, Action: askuser.ActionAccept})
	if err != nil {
		t.Fatal(err)
	}
	op := idempotency.Operation{
		Key:         idempotency.OperationKey{IdentityID: identityctx.LocalOperatorIdentity, Scope: idempotency.ScopeHTTPMutation, Key: "resume-key"},
		Fingerprint: fingerprint,
	}
	ctx, err := idempotency.WithOperation(identityctx.WithIdentityID(context.Background(), identityctx.LocalOperatorIdentity), op)
	if err != nil {
		t.Fatal(err)
	}

	committer := &operationRecorder{ResumeCommitter: r.resumeCommitter}
	r.resumeCommitter = committer
	if _, err := r.SubmitAnswer(ctx, token, ResponseInput{Action: askuser.ActionAccept, Content: "yes"}); err != nil {
		t.Fatalf("SubmitAnswer: %v", err)
	}
	if !committer.seen || committer.operation != op {
		t.Fatalf("resume operation = %+v (seen %v), want %+v", committer.operation, committer.seen, op)
	}
}

// operationRecorder records the operation on the context the resume transaction is handed.
type operationRecorder struct {
	ResumeCommitter
	operation idempotency.Operation
	seen      bool
}

func (o *operationRecorder) CommitResume(ctx context.Context, claim ResumeClaim) error {
	o.operation, o.seen = idempotency.OperationFromContext(ctx)
	return o.ResumeCommitter.CommitResume(ctx, claim)
}
