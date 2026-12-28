//go:build db_integration

package agui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
)

// clear posts /clear and returns its status and the turn the line stands after.
func (b *branchStack) clear() (code, seq int) {
	resp, err := http.Post(b.srv.URL+"/api/conversations/"+b.tid+"/clear", "application/json", nil)
	if err != nil {
		b.t.Error(err)
		return 0, 0
	}
	defer resp.Body.Close()
	var dto clearDTO
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(&dto); err != nil {
			b.t.Error(err)
		}
	}
	return resp.StatusCode, dto.ClearedSeq
}

// wantCleared clears the chat and wants the line after the turn want, which another device reads too.
func (b *branchStack) wantCleared(want int) {
	b.t.Helper()
	if code, seq := b.clear(); code != http.StatusOK || seq != want {
		b.t.Fatalf("clear = %d after turn %d, want 200 after %d", code, seq, want)
	}
	resp, err := http.Get(b.srv.URL + "/api/conversations/" + b.tid)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	var row struct{ ClearedSeq int }
	if err := json.NewDecoder(resp.Body).Decode(&row); err != nil || row.ClearedSeq != want {
		b.t.Errorf("the page reads the line after %d, %v; want %d", row.ClearedSeq, err, want)
	}
}

func TestClearHTTP_NothingSaidBeforeIsReadAgain(t *testing.T) {
	b := newBranchStack(t, answerWith("c1", "A1"), answerWith("c2", "A2"), answerWith("c3", "A3"))
	b.send("zafferano", 0, "head_seq=1 leaf_seq=2")
	b.record("R3")
	b.wantCleared(3)
	// The page has not seen the result yet, and names the turn before it.
	b.send("U2", 2, "head_seq=4 leaf_seq=5")
	b.record("R6")
	b.send("U3", 6, "head_seq=7 leaf_seq=8")

	// The daemon starts again, and the person goes back: after the line, before it, and after it.
	again := branchStackOn(t, migratedPool(t), b.store, b.tid, b.owner, answerWith("d1", "B1"), answerWith("d2", "B2"), answerWith("d3", "B3"))
	again.edit(7, "U3 bis", "head_seq=9 leaf_seq=10")
	again.edit(1, "zafferano bis", "head_seq=11 leaf_seq=12")
	again.edit(5, "", "head_seq=13 leaf_seq=14")

	b.wantRequests("zafferano", "U2", "U2 | A2 | R6 | U3")
	again.wantRequests("U2 | A2 | R6 | U3 bis", "zafferano bis", "U2")
	again.wantTree(
		"msg-1<root:zafferano", "msg-2<msg-1:A1", "msg-3<msg-2:R3", "msg-4<msg-3:U2", "msg-5<msg-4:A2", "msg-6<msg-5:R6",
		"msg-7<msg-6:U3", "msg-8<msg-7:A3", "msg-9<msg-6:U3 bis", "msg-10<msg-9:B1", "msg-11<root:zafferano bis", "msg-12<msg-11:B2",
		"msg-14<msg-4:B3",
	)
}

// Clears come while a message is sent and answered: each stands before the message or after its answer,
// never between the two, or is told that the chat is busy, and the message reads what follows the last one
// before it.
func TestClearHTTP_AMessageOfTheSameInstant(t *testing.T) {
	const rounds = 15
	answers := make([]agenttest.FakeTurn, rounds)
	for i := range answers {
		answers[i] = answerWith(fmt.Sprintf("c%d", i), fmt.Sprintf("A%d", i))
	}
	b := newMainStack(t, answers...)
	send := func(i int) int {
		body := fmt.Sprintf(`{"threadId":%q,"messages":[{"id":"m","role":"user","content":"U%d"}]}`, b.tid, i)
		for {
			resp, err := http.Post(b.srv.URL+"/agent/run", "application/json", strings.NewReader(body))
			if err != nil {
				t.Error(err)
				return 0
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusConflict {
				return resp.StatusCode
			}
		}
	}
	// last is the turn written last, and from the one the clear in force stands after.
	from, last, busy := 0, 0, 0
	for i := range rounds {
		var answered atomic.Bool
		var device sync.WaitGroup
		before := from
		device.Go(func() {
			for !answered.Load() {
				switch code, seq := b.clear(); {
				case code == http.StatusConflict:
					busy++
				case code != http.StatusOK || seq != last && seq != last+2:
					t.Errorf("round %d: clear = %d after turn %d; want it after %d or %d", i, code, seq, last, last+2)
				case seq == last:
					before, from = seq, seq
				default:
					from = seq
				}
			}
		})
		code := send(i)
		answered.Store(true)
		device.Wait()
		requests := b.client.RecordedRequests()
		read := strings.Count(branchTurns(requests[len(requests)-1]), " | ") + 1
		if want := last - before + 1; code != http.StatusOK || read != want {
			t.Fatalf("round %d: message %d, and the model reads %d turns, want %d after a clear at %d of %d", i, code, read, want, before, last)
		}
		last += 2
	}
	if busy == 0 {
		t.Error("no clear met a run")
	}
}

func TestClearHTTP_ACardThatWaitsRefusesIt(t *testing.T) {
	h := newParkedHTTP(t, true, &parkedSkill{}, gatedRound(agenttest.MakeToolCall("G", "skill_manage", deleteFirst)),
		agenttest.TextChunks("stop", "va bene"))
	h.run(h.userRun("delete the first skill"))
	clearedAfter := func() int {
		store := conversations.New(h.pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
		conv, err := store.GetForIdentity(ownerCtx(), h.convID, localIdentityID)
		if err != nil {
			t.Fatal(err)
		}
		return conv.ClearedSeq
	}
	want := func(step string, status int) {
		t.Helper()
		if code, body := h.post("/api/conversations/"+h.convID+"/clear", ""); code != status {
			t.Errorf("%s: clear = %d %s, want %d", step, code, body, status)
		}
	}
	cards := h.cards()
	want("a card waits", http.StatusLocked)
	if len(cards) != 1 || len(h.cards()) != 1 || clearedAfter() != 0 {
		t.Fatalf("%d cards, then %d, cleared after %d; want the one card and nothing changed", len(cards), len(h.cards()), clearedAfter())
	}
	h.decide(cards["G"], askuser.ActionDecline, outcomeContinued)
	h.settled()
	want("the answer went on", http.StatusOK)
	if clearedAfter() == 0 {
		t.Error("the chat is not cleared")
	}
}

func TestClearHTTP_AStrangersChatIsNotFound(t *testing.T) {
	b := newMainStack(t, answerWith("c1", "A1"))
	b.send("U1", 0, "head_seq=1 leaf_seq=2")
	other := newMainStack(t)
	resp, err := http.Post(other.srv.URL+"/api/conversations/"+b.tid+"/clear", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	conv, err := b.store.GetForIdentity(identityctx.WithIdentityID(t.Context(), b.owner), b.tid, b.owner)
	if resp.StatusCode != http.StatusNotFound || err != nil || conv.ClearedSeq != 0 {
		t.Errorf("a stranger's clear = %d, and the chat is cleared after %d, %v; want 404 and nothing", resp.StatusCode, conv.ClearedSeq, err)
	}
}
