//go:build db_integration

package conversations

import (
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

// What the cockpit's "this chat is nearly full" is read from: a summary or a /clear puts the fill
// of the last request and the failures before it behind the chat.
func TestNearlyFullFiguresFollowTheSummaryAndTheClear(t *testing.T) {
	s := newStore(t, migratedPool(t))
	ctx, id := ownerCtx(), newConversation(t, s)
	seq := 0
	say := func(role string, fill int) {
		t.Helper()
		seq++
		p := AppendTurnParams{ConversationID: id, Seq: seq, Role: role, Content: "words", ContextTokens: fill}
		if err := s.AppendTurn(ctx, p); err != nil {
			t.Fatalf("append turn %d: %v", seq, err)
		}
	}
	fail := func() {
		t.Helper()
		if err := s.insertContextRotEvent(ctx, id, rotActionCompactionFailedHardDrop, 1, 9, 5); err != nil {
			t.Fatalf("insert rot event: %v", err)
		}
	}
	expect := func(when string, fill int64, events int) {
		t.Helper()
		conv, err := s.GetForIdentity(ctx, id, localID)
		if err != nil {
			t.Fatalf("%s: get: %v", when, err)
		}
		listed, err := s.ListContextRotEvents(ctx, id)
		if err != nil {
			t.Fatalf("%s: list: %v", when, err)
		}
		if conv.LastInputTokens != fill || len(listed) != events {
			t.Fatalf("%s: fill %d and %d events, want %d and %d",
				when, conv.LastInputTokens, len(listed), fill, events)
		}
	}

	say(llm.RoleUser, 0)
	say(llm.RoleAssistant, 900)
	fail()
	expect("before", 900, 1)

	if err := s.SaveCompaction(ctx, id, id, Compaction{Summary: "s", Model: "m", CoversThroughSeq: 1, SourceTurns: 1}); err != nil {
		t.Fatalf("save compaction: %v", err)
	}
	expect("after a summary", 0, 0)

	say(llm.RoleUser, 0)
	say(llm.RoleAssistant, 100)
	fail()
	expect("after the next request", 100, 1)

	if _, err := s.Clear(ctx, id); err != nil {
		t.Fatalf("clear: %v", err)
	}
	expect("after /clear", 0, 0)

	// Only the newest failure is read: an ordinary drop says nothing about the chat, however new.
	say(llm.RoleUser, 0)
	say(llm.RoleAssistant, 200)
	fail()
	fail()
	if err := s.insertContextRotEvent(ctx, id, rotActionHardDropPairs, 1, 9, 5); err != nil {
		t.Fatalf("insert rot event: %v", err)
	}
	expect("after two failures and an ordinary drop", 200, 1)
	if listed, err := s.ListContextRotEvents(ctx, id); err != nil || listed[0].Action != rotActionCompactionFailedHardDrop {
		t.Fatalf("the event read = %+v (%v), want the failure", listed, err)
	}
}
