//go:build db_integration

package runner

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A draft an older version held to send at once, found pending after the upgrade: it can be declined
// and never sent.
func TestAnOldImmediateDraftIsDeclinedAndNeverSent(t *testing.T) {
	pool := migratedRunnerPool(t)
	r, convStore, pauseStore := newIntegrationRunner(t, pool, agenttest.NewFakeClient())
	r.messageDrafts = messagedrafts.NewStore(pool)
	spy := &trustedSendSpy{}
	r.registry.Register(spy)
	conversationID := newIntegrationConversation(t, pool, convStore)
	ctx := ownerCtx()
	draftID := pgtest.OldImmediateDraft(t, pool, localIdentityID, conversationID, "call-review")

	// A persisted draft without its pause is never exposed as actionable.
	listed, err := r.ListMessageDrafts(ctx, conversationID)
	if err != nil || len(listed) != 0 {
		t.Fatalf("orphan review exposed: %d drafts, error %v", len(listed), err)
	}
	if pending, err := r.ListPendingMessageDraftsForIdentity(ctx, 50); err != nil || waitsForReview(pending, draftID) {
		t.Fatalf("orphan review exposed across conversations: %+v, error %v", pending, err)
	}
	// Nor is it sent: a send without its pause fails before the draft is claimed (FW1b P352a).
	if _, err := r.ResolveMessageDraft(ctx, draftID, "send", nil); !errors.Is(err, messagedrafts.ErrUnavailable) {
		t.Fatalf("send of an orphan review = %v, want ErrUnavailable", err)
	}
	if got, err := r.messageDrafts.Get(ctx, localIdentityID, draftID); err != nil || got.Status != messagedrafts.StatusPending {
		t.Fatalf("orphan review after a send = %+v, %v; want it still pending", got, err)
	}
	if err := pauseStore.Insert(ctx, askuser.InsertParams{
		Token: uuid.NewString(), ConversationID: conversationID, Kind: "approval",
		Question: "Review before sending", Priority: 90, ToolCallID: "call-review",
		ResumeContext: json.RawMessage(`{"type":"message_draft","draft_id":"` + draftID + `"}`),
	}); err != nil {
		t.Fatalf("persist review pause: %v", err)
	}
	listed, err = r.ListMessageDrafts(ctx, conversationID)
	if err != nil || len(listed) != 1 || listed[0].ID != draftID {
		t.Fatalf("review not joined to its pause: %+v, error %v", listed, err)
	}
	if pending, err := r.ListPendingMessageDraftsForIdentity(ctx, 50); err != nil || !waitsForReview(pending, draftID) {
		t.Fatalf("review not listed across conversations: %+v, error %v", pending, err)
	}
	// Nothing sends it any more, with its card or without, and an edit changes nothing.
	for _, edits := range []json.RawMessage{nil, json.RawMessage(`{"message":"edited"}`)} {
		if _, err := r.ResolveMessageDraft(ctx, draftID, "send", edits); !errors.Is(err, messagedrafts.ErrUnavailable) {
			t.Fatalf("send of an old draft = %v, want ErrUnavailable", err)
		}
	}
	if got, err := r.messageDrafts.Get(ctx, localIdentityID, draftID); err != nil || got.Status != messagedrafts.StatusPending || spy.executions != 0 {
		t.Fatalf("old draft after a send = %+v, %v, %d executions; want it still pending", got, err, spy.executions)
	}
	resolution, err := r.ResolveMessageDraft(ctx, draftID, "decline", nil)
	if err != nil || resolution.Status != messagedrafts.StatusDeclined {
		t.Fatalf("decline review: %+v, error %v", resolution, err)
	}
	if countPersistedToolTurns(t, pool, conversationID) != 1 {
		t.Fatal("decline must persist exactly one tool answer")
	}
	var answer string
	var held bool
	asOwner(t, pool, localIdentityID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT content, held FROM aura.conversation_turns WHERE conversation_id=$1 AND role='tool'`,
			conversationID).Scan(&answer, &held)
	})
	if answer != "user declined to send the message" {
		t.Fatalf("decline answer = %q, want no-send instruction", answer)
	}
	if !held {
		t.Fatal("a declined message is not marked as never run: a reload shows it as completed")
	}
	listed, err = r.ListMessageDrafts(ctx, conversationID)
	if err != nil || len(listed) != 0 {
		t.Fatalf("declined review remains actionable: %+v, error %v", listed, err)
	}
	if pending, err := r.ListPendingMessageDraftsForIdentity(ctx, 50); err != nil || waitsForReview(pending, draftID) {
		t.Fatalf("declined review still waits across conversations: %+v, error %v", pending, err)
	}
	if _, err := r.ResolveMessageDraft(ctx, draftID, "decline", nil); !errors.Is(err, messagedrafts.ErrUnavailable) {
		t.Fatalf("a second decline should not append another answer, got %v", err)
	}
}

// waitsForReview looks for this test's draft only: the shared integration database can hold other
// tests' reviews for the same identity.
func waitsForReview(pending []messagedrafts.Draft, draftID string) bool {
	return slices.ContainsFunc(pending, func(draft messagedrafts.Draft) bool { return draft.ID == draftID })
}
