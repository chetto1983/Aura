//go:build db_integration

// The main chat over HTTP (spec 2026-12-27, sections 1.6 and 1.7): one line whatever the device, and
// its history in parts. Run via:
//
//	go test -tags db_integration -race ./internal/agui -run TestMainChat -count=1
package agui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
)

// Two devices have the chat open and the second has not seen what the first did: its message goes on
// from the last turn, which the model reads.
func TestMainChatGoesOnFromTheLastTurnWhateverThePageNames(t *testing.T) {
	b := newMainStack(t, answerWith("c1", "A1"), answerWith("c2", "A2"), answerWith("c3", "A3"), answerWith("c4", "A4"))
	b.send("U1", 0, "head_seq=1 leaf_seq=2")
	b.send("U2 from the computer", 2, "head_seq=3 leaf_seq=4")
	b.send("U3 from the phone", 2, "head_seq=5 leaf_seq=6")
	b.send("U4 from a page of another chat", 999, "head_seq=7 leaf_seq=8")

	b.wantRequests("U1", "U1 | A1 | U2 from the computer", "U1 | A1 | U2 from the computer | A2 | U3 from the phone",
		"U1 | A1 | U2 from the computer | A2 | U3 from the phone | A3 | U4 from a page of another chat")
	b.wantTree(
		"msg-1<root:U1", "msg-2<msg-1:A1", "msg-3<msg-2:U2 from the computer", "msg-4<msg-3:A2",
		"msg-5<msg-4:U3 from the phone", "msg-6<msg-5:A3", "msg-7<msg-6:U4 from a page of another chat", "msg-8<msg-7:A4",
	)
}

// Devices send in the same second from the same screen: one runs, and another that finds the chat busy
// runs after it. Every message stays, with its answer, and none goes under another.
func TestMainChatTakesTwoMessagesOfTheSameSecondOnOneLine(t *testing.T) {
	const pages = 6
	answers := make([]agenttest.FakeTurn, pages+1)
	for i := range answers {
		answers[i] = answerWith(fmt.Sprintf("c%d", i), fmt.Sprintf("A%d", i))
	}
	b := newMainStack(t, answers...)
	b.send("U", 0, "head_seq=1 leaf_seq=2")

	var devices sync.WaitGroup
	for i := range pages {
		devices.Go(func() {
			body := fmt.Sprintf(`{"threadId":%q,"messages":[{"id":"m","role":"user","content":"device %d"}],"aura":{"parent_seq":2}}`, b.tid, i)
			for code := http.StatusConflict; code == http.StatusConflict; {
				resp, err := http.Post(b.srv.URL+"/agent/run", "application/json", strings.NewReader(body))
				if err != nil {
					t.Error(err)
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if code = resp.StatusCode; code != http.StatusOK && code != http.StatusConflict {
					t.Errorf("device %d = %d, want 200, or 409 while another runs", i, code)
				}
			}
		})
	}
	devices.Wait()

	turns, err := b.store.LoadDisplayTurns(identityctx.WithIdentityID(t.Context(), b.owner), b.tid)
	if err != nil {
		t.Fatal(err)
	}
	users := 0
	for i, turn := range turns {
		if turn.ParentSeq != i {
			t.Errorf("turn %d hangs from %d: the chat has two lines", turn.Seq, turn.ParentSeq)
		}
		if turn.Message.Role == llm.RoleUser {
			users++
		}
	}
	if users != pages+1 || len(turns) != 2*(pages+1) {
		t.Errorf("%d messages and %d turns stored, want %d messages, each with its answer", users, len(turns), pages+1)
	}
}

type servedPart struct {
	Messages []map[string]any `json:"messages"`
	FirstSeq int              `json:"firstSeq"`
	Earlier  bool             `json:"earlier"`
}

func (b *branchStack) history(query string) servedPart {
	b.t.Helper()
	resp, err := http.Get(b.srv.URL + "/threads/" + b.tid + "/messages" + query)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	var part servedPart
	if err := json.NewDecoder(resp.Body).Decode(&part); err != nil || resp.StatusCode != http.StatusOK {
		b.t.Fatalf("GET messages%s = %d, %v", query, resp.StatusCode, err)
	}
	return part
}

// The parts carry the messages of the whole answer, each with its decorations: read one before the
// other and joined, they are it.
func TestMainChatPartsAreTheWholeAnswer(t *testing.T) {
	b := newMainStack(t)
	ctx := identityctx.WithIdentityID(t.Context(), b.owner)
	call := []byte(`[{"id":"c%d","type":"function","function":{"name":"web_search","arguments":"{}"}}]`)
	for n := range 60 {
		for _, turn := range []conversations.AppendTurnParams{
			{Role: llm.RoleUser, Content: fmt.Sprintf("question %d", n)},
			{Role: llm.RoleAssistant, ToolCalls: []byte(fmt.Sprintf(string(call), n))},
			{Role: llm.RoleTool, ToolCallID: fmt.Sprintf("c%d", n), Content: `[{"title":"T","url":"https://example.com/` + fmt.Sprint(n) + `"}]`, Held: n%7 == 0},
			{Role: llm.RoleAssistant, Content: "answer [1]", Reasoning: "because", ReasoningDurationMS: 5},
			{Role: llm.RoleAssistant, Content: "stopped", Interrupted: conversations.InterruptedStopped},
		} {
			turn.ConversationID = b.tid
			if err := b.store.AppendTurn(ctx, turn); err != nil {
				t.Fatal(err)
			}
		}
	}
	whole := b.history("")
	var joined []map[string]any
	for part, reads := b.history("?turns=60"), 1; ; part, reads = b.history(fmt.Sprintf("?before=%d&turns=60", part.FirstSeq)), reads+1 {
		if part.Messages[0]["parentId"] != nil {
			t.Errorf("the part from %d hangs from %v, which it does not hold", part.FirstSeq, part.Messages[0]["parentId"])
		}
		if part.FirstSeq > 1 {
			part.Messages[0]["parentId"] = fmt.Sprintf("msg-%d", part.FirstSeq-1)
		}
		joined = append(part.Messages, joined...)
		if !part.Earlier {
			if reads < 4 {
				t.Errorf("300 turns came in %d reads", reads)
			}
			break
		}
	}
	for _, m := range joined {
		if m["createdAt"] == nil {
			t.Fatalf("%v has no time", m["id"])
		}
		delete(m, "createdAt")
	}
	if !reflect.DeepEqual(joined, whole.Messages) {
		t.Fatalf("the parts joined are not the whole answer: %d and %d messages", len(joined), len(whole.Messages))
	}
}

// A call parked for the person stays a waiting card in the last part of a long chat, whose cut leaves
// everything else behind.
func TestHistoryEndKeepsTheParkedCall(t *testing.T) {
	h := newParkedHTTP(t, false, &parkedSkill{}, gatedRound(agenttest.MakeToolCall("G", "skill_manage", deleteFirst)))
	store := conversations.New(h.pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	for n := range 100 {
		for _, role := range []string{llm.RoleUser, llm.RoleAssistant} {
			if err := store.AppendTurn(ownerCtx(), conversations.AppendTurnParams{ConversationID: h.convID, Role: role, Content: fmt.Sprintf("%s %d", role, n)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	h.run(h.userRun("delete the first skill"))
	if len(h.cards()) != 1 {
		t.Fatalf("%d cards, want the parked call's", len(h.cards()))
	}

	b := &branchStack{t: t, srv: h.srv, tid: h.convID}
	end, whole := b.history("?turns=60"), b.history("")
	if !end.Earlier || len(end.Messages) >= len(whole.Messages) {
		t.Fatalf("the end has %d of %d messages, earlier %v: nothing was cut", len(end.Messages), len(whole.Messages), end.Earlier)
	}
	last := end.Messages[len(end.Messages)-1]
	calls, _ := last["toolCalls"].([]any)
	if len(calls) != 1 {
		t.Fatalf("the last message is %v, want the call that waits, with no result", last)
	}
	if call := calls[0].(map[string]any); call["id"] != "G" || call["awaitingInput"] != true || call["parked"] != true {
		t.Errorf("the parked call = %v, want it waiting for the person", call)
	}
}
