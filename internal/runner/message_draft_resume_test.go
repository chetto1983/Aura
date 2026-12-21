package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
)

func TestMessageDraftReviewRejectsUnavailableContext(t *testing.T) {
	r, _, _ := newTestRunner(t, agenttest.NewFakeClient())
	if _, err := r.ListMessageDrafts(context.Background(), "conversation"); !errors.Is(err, messagedrafts.ErrUnavailable) {
		t.Fatalf("list without owner and store: %v", err)
	}
	if _, err := r.ResolveMessageDraft(context.Background(), "draft", "send", nil); !errors.Is(err, messagedrafts.ErrUnavailable) {
		t.Fatalf("resolve without store: %v", err)
	}
	r.messageDrafts = messagedrafts.NewStore(nil)
	ctx := identityctx.WithIdentityID(context.Background(), identityctx.LocalOperatorIdentity)
	if _, err := r.ResolveMessageDraft(ctx, "draft", "invalid", json.RawMessage(`{}`)); !errors.Is(err, messagedrafts.ErrUnavailable) {
		t.Fatalf("invalid decision reached the store: %v", err)
	}
}

func TestReviewedMessageDispositionAndAnswer(t *testing.T) {
	if status, code := agent.ReviewedMessageOutcome(nil); status != messagedrafts.StatusSent || code != "ok" {
		t.Fatalf("successful transport: %s %q", status, code)
	}
	if status, code := agent.ReviewedMessageOutcome(errors.New("connection lost")); status != messagedrafts.StatusUncertain || code != "unknown_effect" {
		t.Fatalf("unknown transport effect: %s %q", status, code)
	}
	// A send stopped before dispatch had no effect: the model must be told it was not sent.
	notSent := fmt.Errorf("execute: %w", errors.Join(agent.ErrToolNotExecuted, errors.New("operation refused")))
	if status, code := agent.ReviewedMessageOutcome(notSent); status != messagedrafts.StatusFailed || code != "no_effect" {
		t.Fatalf("send stopped before dispatch: %s %q", status, code)
	}
	for _, tc := range []struct {
		status messagedrafts.Status
		want   string
	}{
		{messagedrafts.StatusSent, "message sent"},
		{messagedrafts.StatusFailed, "message was not sent"},
		{messagedrafts.StatusUncertain, "message delivery is uncertain; do not retry this call automatically"},
	} {
		if got := reviewedMessageAnswer(tc.status); got != tc.want {
			t.Fatalf("%s answer = %q, want %q", tc.status, got, tc.want)
		}
	}
}

// The failure detail names Aura's own refusal, but never echoes what a transport error
// might carry: the recipient or the text of the message.
func TestReviewedSendFailureDetailKeepsMessageContentOut(t *testing.T) {
	refused := fmt.Errorf("%w: missing model round", agent.ErrToolNotExecuted)
	if got := reviewedSendFailureDetail(refused); !strings.Contains(got, "missing model round") {
		t.Fatalf("pre-dispatch detail = %q, want the refusal reason", got)
	}
	private := errors.New("send to 393331234567 failed: Ricordati di fare un test")
	if got := reviewedSendFailureDetail(private); strings.Contains(got, "3933") || strings.Contains(got, "Ricordati") {
		t.Fatalf("transport detail leaked message content: %q", got)
	}
}

type fakeIdentityPauses struct {
	*fakePauseStore
	pendings []askuser.Pending
	err      error
	limit    int
}

func (f *fakeIdentityPauses) ListPendingAllForIdentity(_ context.Context, _ string, limit int) ([]askuser.Pending, error) {
	f.limit = limit
	return f.pendings, f.err
}

type fakeIdentityDrafts struct {
	active       []messagedrafts.Draft
	reconciled   map[string]messagedrafts.Draft
	listErr      error
	reconcileErr error
}

func (f *fakeIdentityDrafts) ListPendingForIdentity(context.Context, string) ([]messagedrafts.Draft, error) {
	return f.active, f.listErr
}

func (f *fakeIdentityDrafts) Reconcile(_ context.Context, _, draftID string) (messagedrafts.Draft, error) {
	if f.reconcileErr != nil {
		return messagedrafts.Draft{}, f.reconcileErr
	}
	draft, ok := f.reconciled[draftID]
	if !ok {
		return messagedrafts.Draft{}, messagedrafts.ErrUnavailable
	}
	return draft, nil
}

func reviewPause(conversationID, toolCallID, draftID string) askuser.Pending {
	return askuser.Pending{
		ConversationID: conversationID, ToolCallID: toolCallID, Kind: "approval",
		ResumeContext: json.RawMessage(`{"type":"message_draft","draft_id":"` + draftID + `"}`),
	}
}

func pendingDraft(id, conversationID, toolCallID string, status messagedrafts.Status) messagedrafts.Draft {
	return messagedrafts.Draft{ID: id, ConversationID: conversationID, ToolCallID: toolCallID, Status: status}
}

func TestListPendingMessageDraftsForIdentity_JoinsPauses(t *testing.T) {
	ctx := context.Background()
	pauses := &fakeIdentityPauses{pendings: []askuser.Pending{
		reviewPause("conv-b", "call-listed-b", "listed-b"),
		{ConversationID: "conv-a", ToolCallID: "call-tool", Kind: "approval", ResumeContext: json.RawMessage(`{"type":"tool_approval"}`)},
		reviewPause("conv-a", "call-gone", "gone"),
		reviewPause("conv-a", "call-declined", "declined"),
		reviewPause("conv-a", "call-expired", "expired"),
		reviewPause("conv-a", "call-other", "wrong-call"),
		reviewPause("conv-other", "call-wrong-conv", "wrong-conv"),
		reviewPause("conv-a", "call-garbage", "not-a-uuid"),
		{ConversationID: "conv-a", ToolCallID: "call-no-id", ResumeContext: json.RawMessage(`{"type":"message_draft"}`)},
		reviewPause("conv-a", "call-listed-a", "listed-a"),
	}}
	store := &fakeIdentityDrafts{
		active: []messagedrafts.Draft{
			pendingDraft("listed-a", "conv-a", "call-listed-a", messagedrafts.StatusPending),
			pendingDraft("listed-b", "conv-b", "call-listed-b", messagedrafts.StatusPending),
			pendingDraft("orphan", "conv-a", "call-orphan", messagedrafts.StatusPending),
			pendingDraft("wrong-call", "conv-a", "call-wrong", messagedrafts.StatusPending),
			pendingDraft("wrong-conv", "conv-a", "call-wrong-conv", messagedrafts.StatusPending),
		},
		reconciled: map[string]messagedrafts.Draft{
			"declined": pendingDraft("declined", "conv-a", "call-declined", messagedrafts.StatusDeclined),
			"expired":  pendingDraft("expired", "conv-a", "call-expired", messagedrafts.StatusExpired),
		},
	}
	drafts, err := pendingDraftsForIdentity(ctx, identityctx.LocalOperatorIdentity, 50, pauses, store)
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	var ids []string
	for _, draft := range drafts {
		ids = append(ids, draft.ID)
	}
	if strings.Join(ids, ",") != "listed-b,listed-a" || pauses.limit != 50 {
		t.Fatalf("listed %v with limit %d, want [listed-b listed-a] with 50", ids, pauses.limit)
	}

	for name, broken := range map[string]func(*fakeIdentityPauses, *fakeIdentityDrafts){
		"pause read": func(p *fakeIdentityPauses, _ *fakeIdentityDrafts) { p.err = errors.New("pauses down") },
		"draft read": func(_ *fakeIdentityPauses, d *fakeIdentityDrafts) { d.listErr = errors.New("drafts down") },
		"reconcile":  func(_ *fakeIdentityPauses, d *fakeIdentityDrafts) { d.reconcileErr = errors.New("reconcile down") },
	} {
		failingPauses, failingStore := *pauses, *store
		broken(&failingPauses, &failingStore)
		if drafts, err := pendingDraftsForIdentity(ctx, identityctx.LocalOperatorIdentity, 50, &failingPauses, &failingStore); err == nil || drafts != nil {
			t.Fatalf("%s failure gave %v, %v; want an error and no list", name, drafts, err)
		}
	}
}

func TestListPendingMessageDraftsForIdentity_UnavailableWithoutLister(t *testing.T) {
	r, _, plain := newTestRunner(t, agenttest.NewFakeClient())
	owner := identityctx.WithIdentityID(context.Background(), identityctx.LocalOperatorIdentity)
	if _, err := r.ListPendingMessageDraftsForIdentity(owner, 50); !errors.Is(err, messagedrafts.ErrUnavailable) {
		t.Fatalf("without a draft store: %v", err)
	}
	r.messageDrafts = messagedrafts.NewStore(nil)
	if _, err := r.ListPendingMessageDraftsForIdentity(owner, 50); !errors.Is(err, messagedrafts.ErrUnavailable) {
		t.Fatalf("pause store without the identity read: %v", err)
	}
	r.pause = &fakeIdentityPauses{fakePauseStore: plain}
	if _, err := r.ListPendingMessageDraftsForIdentity(context.Background(), 50); !errors.Is(err, messagedrafts.ErrUnavailable) {
		t.Fatalf("without an owner: %v", err)
	}
}
