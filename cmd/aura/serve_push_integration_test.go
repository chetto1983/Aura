//go:build db_integration

package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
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
	reader := waitingPauses{pauses: pauses, cards: cards}

	convID := uuid.NewString()
	if _, err := conv.Create(ctx, conversations.CreateParams{ID: convID, IdentityID: anna, Model: "test", Metadata: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	card, question := uuid.NewString(), uuid.NewString()
	err := committer.CommitPause(ctx,
		conversations.AppendTurnParams{ConversationID: convID, Role: llm.RoleAssistant, ToolCalls: json.RawMessage(
			`[{"id":"a","type":"function","function":{"name":"mail__send","arguments":"{}"}},{"id":"b","type":"function","function":{"name":"ask_user","arguments":"{}"}}]`)},
		[]askuser.InsertParams{
			{Token: card, ConversationID: convID, Kind: "approval", Question: "Send?", ToolCallID: "a", ResumeContext: json.RawMessage(`{"type":"tool_approval"}`)},
			{Token: question, ConversationID: convID, Kind: "clarification", Question: "Which?", ToolCallID: "b"},
		},
		[]toolapprovals.Input{{
			IdentityID: anna, ConversationID: convID, PauseToken: card, ToolCallID: "a", ToolName: "mail__send",
			Source: toolapprovals.SourceGateway, ExecuteArgs: json.RawMessage(`{"subject":"x"}`), Fingerprint: strings.Repeat("a", 64),
			Title: "Send a message",
		}})
	if err != nil {
		t.Fatal(err)
	}
	reads := func(person, token string, want push.Waiting) {
		t.Helper()
		if got, err := reader.Waiting(t.Context(), person, token); err != nil || got != want {
			t.Errorf("reads %+v, %v; want %+v", got, err, want)
		}
	}
	reads(anna, card, push.Waiting{Open: true, ConversationID: convID, Kind: push.WaitingApproval, Title: "Send a message"})
	reads(anna, question, push.Waiting{Open: true, ConversationID: convID})
	reads(bruno, card, push.Waiting{})

	if err := pauses.MarkResumed(ctx, question, askuser.ResumeAnswer{Action: askuser.ActionAccept, Content: "sì"}); err != nil {
		t.Fatal(err)
	}
	reads(anna, question, push.Waiting{})
	if err := conv.Delete(ctx, convID); err != nil {
		t.Fatal(err)
	}
	reads(anna, card, push.Waiting{})
}
