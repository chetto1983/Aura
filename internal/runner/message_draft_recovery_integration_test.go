//go:build db_integration

package runner

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// An older version that died between claiming a send and writing its outcome left the draft dispatching.
// After the restart the sweep closes it as uncertain, and its review answers "do not retry" without
// running the send a second time.
func TestASendCutShortByARestartResumesAsUncertainWithoutASecondSend(t *testing.T) {
	pool := migratedRunnerPool(t)
	ctx := ownerCtx()
	_, convStore, pauseStore := newIntegrationRunner(t, pool, agenttest.NewFakeClient())
	conversationID := newIntegrationConversation(t, pool, convStore)
	draftID := pgtest.OldImmediateDraft(t, pool, localIdentityID, conversationID, "call-restart")
	if err := pauseStore.Insert(ctx, askuser.InsertParams{
		Token: uuid.NewString(), ConversationID: conversationID, Kind: "approval",
		Question: "Review before sending", Priority: 90, ToolCallID: "call-restart",
		ResumeContext: json.RawMessage(`{"type":"message_draft","draft_id":"` + draftID + `"}`),
	}); err != nil {
		t.Fatalf("persist review pause: %v", err)
	}
	pgtest.StartOldDispatch(t, pool, localIdentityID, draftID)
	asOwner(t, pool, localIdentityID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE aura.message_drafts SET dispatch_started_at=now()-interval '31 minutes' WHERE id=$1`, draftID)
		return err
	})

	restarted, _, _ := newIntegrationRunner(t, pool, agenttest.NewFakeClient())
	restarted.messageDrafts = messagedrafts.NewStore(pool)
	spy := &trustedSendSpy{}
	restarted.registry.Register(spy)
	if _, err := restarted.messageDrafts.Recover(ctx, localIdentityID); err != nil {
		t.Fatalf("recovery sweep: %v", err)
	}
	swept, err := restarted.messageDrafts.Get(ctx, localIdentityID, draftID)
	if err != nil || swept.Status != messagedrafts.StatusUncertain || swept.OutcomeCode != "interrupted" {
		t.Fatalf("after the sweep the draft is %s/%q (%v), want uncertain/interrupted", swept.Status, swept.OutcomeCode, err)
	}
	listed, err := restarted.ListMessageDrafts(ctx, conversationID)
	if err != nil || len(listed) != 1 || listed[0].ID != draftID {
		t.Fatalf("the unanswered review is not listed after the restart: %+v, error %v", listed, err)
	}
	resolution, err := restarted.ResolveMessageDraft(ctx, draftID, "send", nil)
	if err != nil || resolution.Status != messagedrafts.StatusUncertain {
		t.Fatalf("resolve after the restart: %+v, error %v", resolution, err)
	}
	if spy.executions != 0 {
		t.Fatalf("the send ran %d more times after the restart", spy.executions)
	}
	if countPersistedToolTurns(t, pool, conversationID) != 1 {
		t.Fatal("the review must persist exactly one tool answer")
	}
	var answer string
	asOwner(t, pool, localIdentityID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT content FROM aura.conversation_turns WHERE conversation_id=$1 AND role='tool'`,
			conversationID).Scan(&answer)
	})
	if answer != "message delivery is uncertain; do not retry this call automatically" {
		t.Fatalf("answer = %q, want the do-not-retry instruction", answer)
	}
	if _, err := restarted.ResolveMessageDraft(ctx, draftID, "send", nil); !errors.Is(err, messagedrafts.ErrUnavailable) {
		t.Fatalf("a second resolve should not append another answer, got %v", err)
	}
}
