//go:build db_integration

package main

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// taskHomes is the adapter over a fresh person with one conversation of theirs.
func taskHomes(t *testing.T) (homes conversationRecorder, pool *pgxpool.Pool, owner, convID string) {
	t.Helper()
	pool = mcpAuditMigratedPool(t)
	owner, convID = uuid.NewString(), uuid.NewString()
	ctx := identityctx.WithIdentityID(t.Context(), owner)
	if _, err := pool.Exec(ctx, "INSERT INTO aura.identities (id, name, kind) VALUES ($1,$2,'user')", owner, "task-home-"+owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DELETE FROM aura.identities WHERE id=$1", owner) })
	conv := conversations.New(pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	if _, err := conv.Create(ctx, conversations.CreateParams{ID: convID, IdentityID: owner, Model: "test"}); err != nil {
		t.Fatal(err)
	}
	return conversationRecorder{
		store: conv, runner: runner.New(runner.Deps{Conv: conv, Identity: identity.New(pool)}), telegram: telegram.New(pool),
	}, pool, owner, convID
}

// A conversation soft-deleted from the cockpit or removed outright counts as gone, and the one a quiet
// job opens to work in belongs to the task's identity, has the task's title and is in the archive.
func TestTaskConversationsSeeADeletedConversationAndOpenAnArchivedOne(t *testing.T) {
	homes, pool, owner, convID := taskHomes(t)
	conv, ctx := homes.store, identityctx.WithIdentityID(t.Context(), owner)

	if exists, err := homes.ConversationExists(ctx, convID, owner); err != nil || !exists {
		t.Fatalf("a live conversation: exists=%v err=%v", exists, err)
	}
	if err := conv.UpdateStatus(ctx, convID, conversations.StatusDeleted); err != nil {
		t.Fatal(err)
	}
	if exists, err := homes.ConversationExists(ctx, convID, owner); err != nil || exists {
		t.Fatalf("a conversation deleted from the cockpit: exists=%v err=%v", exists, err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM aura.conversations WHERE id=$1", convID); err != nil {
		t.Fatal(err)
	}
	if exists, err := homes.ConversationExists(ctx, convID, owner); err != nil || exists {
		t.Fatalf("a conversation removed outright: exists=%v err=%v", exists, err)
	}

	id, err := homes.CreateTaskConversation(t.Context(), owner, "Riordino della memoria")
	if err != nil {
		t.Fatalf("CreateTaskConversation: %v", err)
	}
	got, err := conv.GetForIdentity(t.Context(), id, owner)
	if err != nil {
		t.Fatalf("the task's conversation is not the task identity's: %v", err)
	}
	if got.Title != "Riordino della memoria" || got.Status != conversations.StatusArchived {
		t.Fatalf("the task's conversation is %q/%q, want the task's title and archived", got.Title, got.Status)
	}
}

// Every run of a person's is told in the same main chat, two that need it in the same second included,
// and a stranger's account does not make a chat a channel's thread.
func TestTwoRunsAtOnceMakeOneMainChat(t *testing.T) {
	homes, _, owner, convID := taskHomes(t)
	ids := make([]string, 8)
	var runs sync.WaitGroup
	for i := range ids {
		runs.Go(func() {
			var err error
			if ids[i], err = homes.MainConversation(t.Context(), owner); err != nil {
				t.Error(err)
			}
		})
	}
	runs.Wait()
	if slices.Sort(ids); ids[0] == "" || ids[0] != ids[len(ids)-1] || ids[0] == convID {
		t.Errorf("the runs are told in %q", ids)
	}
	if _, err := homes.MainConversation(t.Context(), "local"); err == nil {
		t.Error("the installation has a main chat")
	}
}

// Only the thread of an account the person links is a channel's. /clear deletes it, and it comes back
// under the id the person's next message reaches.
func TestAClearedTelegramThreadComesBack(t *testing.T) {
	homes, pool, owner, convID := taskHomes(t)
	ctx := identityctx.WithIdentityID(t.Context(), owner)
	account := int64(uuid.New().ID())
	thread := telegram.ThreadConversationID(account)
	kept := func(step, conversationID string, want bool) {
		t.Helper()
		if got, err := homes.KeepChannelThread(t.Context(), conversationID, owner); err != nil || got != want {
			t.Errorf("%s: a channel's thread = %t, %v, want %t", step, got, err, want)
		}
	}
	kept("not linked", thread, false)
	if exists, err := homes.ConversationExists(ctx, thread, owner); err != nil || exists {
		t.Errorf("a thread nobody links was made: %t, %v", exists, err)
	}
	if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO aura.telegram_accounts (telegram_user_id, identity_id) VALUES ($1, $2)", account, owner)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	kept("linked, never written in", thread, true)
	kept("another chat", convID, false)
	if err := homes.store.Delete(ctx, thread); err != nil {
		t.Fatal(err)
	}
	kept("cleared", thread, true)
	if exists, err := homes.ConversationExists(ctx, thread, owner); err != nil || !exists {
		t.Errorf("the cleared thread is back: %t, %v", exists, err)
	}
}

// An open chat learns of a scheduled run's record from the seq of the turn written last, whichever
// way the record is written (internal/cron/dispatch_record.go). A message sent before the chat shows
// them continues after both, and a run's record is written once.
func TestAScheduledRecordRaisesTheTurnWrittenLast(t *testing.T) {
	homes, _, owner, convID := taskHomes(t)
	ctx := identityctx.WithIdentityID(t.Context(), owner)
	last := func(step string, want int) {
		t.Helper()
		if got, err := homes.store.LatestTurnSeq(ctx, convID); err != nil || got != want {
			t.Errorf("%s: the turn written last = %d, %v, want %d", step, got, err, want)
		}
	}
	last("nothing written", 0)
	if err := homes.store.AppendTurn(ctx, conversations.AppendTurnParams{ConversationID: convID, Role: "user", Content: "remind me"}); err != nil {
		t.Fatal(err)
	}
	last("a question", 1)
	for range 2 {
		if err := homes.AppendAssistantTurn(ctx, convID, "run:1", "a reminder"); err != nil {
			t.Fatal(err)
		}
		last("a reminder", 2)
	}
	if err := homes.AppendReportTurn(ctx, convID, "run:2", "[Scheduled task]", "a report", ""); err != nil {
		t.Fatal(err)
	}
	last("a report", 3)
	if leaf, err := homes.store.LeafAfterRecords(ctx, convID, 1); err != nil || leaf != 3 {
		t.Errorf("a message from the question continues turn %d, %v, want the report, 3", leaf, err)
	}
}
