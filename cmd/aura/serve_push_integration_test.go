//go:build db_integration

package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/push"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// The reader on the real stores: a parked call written as the runner writes it is told by its
// record's title, to its own person only, and not at all once it is answered or its conversation is
// deleted.
func TestWaitingPausesReadsTheParkedCall(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	anna, bruno := pgtest.SeedIdentity(t, pool, "push-wait"), pgtest.SeedIdentity(t, pool, "push-wait")
	ctx := identityctx.WithIdentityID(t.Context(), anna)
	conv := conversations.New(pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	pauses, cards := askuser.NewWithPauseTTL(pool, 3600), toolapprovals.NewStore(pool)
	committer := runner.NewPoolResumeCommitter(pool, conv, pauses)
	committer.SetToolApprovals(cards)
	drafts := messagedrafts.NewStore(pool)
	reader := waitingPauses{pauses: pauses, pauseTTL: time.Hour, cards: cards, drafts: drafts}

	convID := uuid.NewString()
	if _, err := conv.Create(ctx, conversations.CreateParams{ID: convID, IdentityID: anna, Model: "test", Metadata: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	draft, err := drafts.Create(ctx, messagedrafts.DraftInput{
		IdentityID: anna, ConversationID: convID, ToolCallID: "c", RegisteredToolName: "whatsapp__send_message",
		Target:       messagedrafts.Target{Recipe: "recipe:whatsapp", Tool: "send_message"},
		OriginalArgs: json.RawMessage(`{"recipient":"+390000000000","message":"Titolo segreto"}`),
		ExpiresAt:    time.Now().Add(30 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	card, question, review := uuid.NewString(), uuid.NewString(), uuid.NewString()
	written := time.Now()
	err = committer.CommitPause(ctx,
		conversations.AppendTurnParams{ConversationID: convID, Role: llm.RoleAssistant, ToolCalls: json.RawMessage(
			`[{"id":"a","type":"function","function":{"name":"mail__send","arguments":"{}"}},{"id":"b","type":"function","function":{"name":"ask_user","arguments":"{}"}},{"id":"c","type":"function","function":{"name":"whatsapp__send_message","arguments":"{}"}}]`)},
		[]askuser.InsertParams{
			{Token: card, ConversationID: convID, Kind: "approval", Question: "Send?", ToolCallID: "a", ResumeContext: json.RawMessage(`{"type":"tool_approval"}`)},
			{Token: question, ConversationID: convID, Kind: "clarification", Question: "Which?", ToolCallID: "b"},
			{Token: review, ConversationID: convID, Kind: "approval", Question: "Review", ToolCallID: "c", ResumeContext: json.RawMessage(`{"type":"message_draft","draft_id":"` + draft.ID + `"}`)},
		},
		[]toolapprovals.Input{{
			IdentityID: anna, ConversationID: convID, PauseToken: card, ToolCallID: "a", ToolName: "mail__send",
			Source: toolapprovals.SourceGateway, ExecuteArgs: json.RawMessage(`{"subject":"x"}`), Fingerprint: strings.Repeat("a", 64),
			Title: "Send a message",
		}})
	if err != nil {
		t.Fatal(err)
	}
	// closesIn is counted from the moment the pauses were written; the clocks may differ a little.
	reads := func(person, token string, want push.Waiting, closesIn time.Duration) {
		t.Helper()
		got, err := reader.Waiting(t.Context(), person, token)
		if off := got.Closes.Sub(written.Add(closesIn)); got.Open && off.Abs() > 5*time.Second {
			t.Errorf("closes %s off %s after it was written", off, closesIn)
		}
		got.Closes = time.Time{}
		if err != nil || got != want {
			t.Errorf("reads %+v, %v; want %+v", got, err, want)
		}
	}
	reads(anna, card, push.Waiting{Open: true, ConversationID: convID, Kind: push.WaitingApproval, Title: "Send a message"}, time.Hour)
	reads(anna, question, push.Waiting{Open: true, ConversationID: convID}, time.Hour)
	reads(anna, review, push.Waiting{Open: true, ConversationID: convID, Kind: push.WaitingDraft}, 30*time.Minute)
	reads(bruno, card, push.Waiting{}, 0)

	if _, err := drafts.Decline(ctx, anna, draft.ID); err != nil {
		t.Fatal(err)
	}
	reads(anna, review, push.Waiting{}, 0)

	if err := pauses.MarkResumed(ctx, question, askuser.ResumeAnswer{Action: askuser.ActionAccept, Content: "sì"}); err != nil {
		t.Fatal(err)
	}
	reads(anna, question, push.Waiting{}, 0)
	if err := conv.Delete(ctx, convID); err != nil {
		t.Fatal(err)
	}
	reads(anna, card, push.Waiting{}, 0)
}
