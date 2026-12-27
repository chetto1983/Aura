//go:build db_integration

// Where a message goes when a scheduled run or a worker wrote in the conversation since its writer's
// screen was read. Run via:
//
//	go test -tags db_integration -race ./internal/conversations -run TestRecords -count=1
package conversations

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
)

// tree is a conversation written turn by turn.
type tree struct {
	t      *testing.T
	s      *Store
	convID string
}

func newTree(t *testing.T) tree {
	t.Helper()
	pool := migratedPool(t)
	s := New(pool, Config{RunDir: t.TempDir(), TurnCapBytes: 4096})
	return tree{t: t, s: s, convID: newConversation(t, s)}
}

// add writes a turn after parent, or after the turn written last when it is -1, and returns its seq.
func (tr tree) add(role, content, key string, parent int) int {
	tr.t.Helper()
	p := AppendTurnParams{ConversationID: tr.convID, Role: role, Content: content, DeliveryKey: key}
	if parent >= 0 {
		p.ParentSeq = &parent
	}
	seq, err := tr.s.AppendTurnSeq(ownerCtx(), p)
	if err != nil {
		tr.t.Fatalf("append %s: %v", content, err)
	}
	return seq
}

func (tr tree) record() int {
	return tr.add(llm.RoleAssistant, "a result", "run:"+uuid.NewString(), -1)
}

func (tr tree) wantLeaf(when string, seq, want int) {
	tr.t.Helper()
	if got, err := tr.s.LeafAfterRecords(ownerCtx(), tr.convID, seq); err != nil || got != want {
		tr.t.Errorf("%s: a message from turn %d continues %d, %v, want %d", when, seq, got, err, want)
	}
}

// parentOf is the turn that seq continues.
func (tr tree) parentOf(seq int) int {
	tr.t.Helper()
	path, err := tr.s.pathTurns(ownerCtx(), tr.convID, seq)
	if err != nil || len(path) < 2 {
		tr.t.Fatalf("path of turn %d: %v, %v", seq, path, err)
	}
	return path[len(path)-2].Seq
}

func TestRecordsAreSteppedOverOnTheMessagesOwnLine(t *testing.T) {
	tr := newTree(t)
	question := tr.add(llm.RoleUser, "U1", "", -1)
	answer := tr.add(llm.RoleAssistant, "A1", "", -1)
	tr.wantLeaf("nothing after the answer", answer, answer)
	tr.wantLeaf("the person's own turn, its answer after it", question, question)

	first := tr.record()
	report := tr.add(llm.RoleAssistant, "a worker's report", "21212121-2121-2121-2121-212121212121:terminal", -1)
	// A report over the cap is stored beside the row: the row alone still tells it.
	long := tr.add(llm.RoleAssistant, strings.Repeat("x", 5000), "run:long", -1)
	tr.wantLeaf("three records", answer, long)
	tr.wantLeaf("from between them", first, long)
	tr.wantLeaf("from the last", long, long)

	next := tr.add(llm.RoleUser, "U2", "", -1)
	tr.wantLeaf("a message after the records", answer, long)
	tr.wantLeaf("the message itself", next, next)
	tr.wantLeaf("a turn that does not exist", 99, 99)

	// The branches of before this change: the message went beside the record.
	tr.add(llm.RoleUser, "beside the report", "", first)
	tr.wantLeaf("a record that is not an only child", answer, first)
	tr.wantLeaf("still past the last of a line", report, long)

	for _, seq := range []int{0, -1, 1 << 40} {
		if _, err := tr.s.LeafAfterRecords(ownerCtx(), tr.convID, seq); !errors.Is(err, ErrTurnNotFound) {
			t.Errorf("turn %d: %v, want ErrTurnNotFound", seq, err)
		}
	}
}

// The read is the caller's own: under another identity the records are not there.
func TestRecordsOfAnotherPersonAreNotRead(t *testing.T) {
	tr := newTree(t)
	answer := tr.add(llm.RoleAssistant, "A1", "", -1)
	tr.record()
	stranger := identityctx.WithIdentityID(context.Background(), uuid.NewString())
	if got, err := tr.s.LeafAfterRecords(stranger, tr.convID, answer); err != nil || got != answer {
		t.Errorf("a stranger's message continues %d, %v, want %d", got, err, answer)
	}
}

// Records land at any moment, the one between a message's check and its first write included: it
// continues whatever was written last.
func TestRecordsWrittenWhileAMessageLandsStayAheadOfIt(t *testing.T) {
	tr := newTree(t)
	seen := tr.add(llm.RoleAssistant, "A", "", -1)
	for round := range 15 {
		var writers sync.WaitGroup
		for i := range 3 {
			writers.Go(func() {
				if _, err := tr.s.AppendTurnSeq(ownerCtx(), AppendTurnParams{
					ConversationID: tr.convID, Role: llm.RoleAssistant, Content: "a result", DeliveryKey: fmt.Sprintf("run:%d-%d", round, i),
				}); err != nil {
					t.Error(err)
				}
			})
		}
		message, err := tr.s.AppendTurnSeq(ownerCtx(), AppendTurnParams{
			ConversationID: tr.convID, Role: llm.RoleUser, Content: "U", ParentSeq: &seen, AfterRecords: true,
		})
		writers.Wait()
		if err != nil {
			t.Fatal(err)
		}
		if parent := tr.parentOf(message); parent != message-1 {
			t.Fatalf("round %d: the message at %d continues %d, want %d, written just before it", round, message, parent, message-1)
		}
		// The screen the next message leaves from ends at this answer.
		seen = tr.add(llm.RoleAssistant, "A", "", -1)
	}
}

// Two pages send from the same screen, past the conversation's lock: neither goes under the other.
func TestRecordsLeaveTwoMessagesSideBySide(t *testing.T) {
	tr := newTree(t)
	seen := tr.add(llm.RoleAssistant, "A", "", -1)
	result := tr.record()
	seqs := make([]int, 2)
	var pages sync.WaitGroup
	for i := range seqs {
		pages.Go(func() {
			var err error
			if seqs[i], err = tr.s.AppendTurnSeq(ownerCtx(), AppendTurnParams{
				ConversationID: tr.convID, Role: llm.RoleUser, Content: "U", ParentSeq: &seen, AfterRecords: true,
			}); err != nil {
				t.Error(err)
			}
		})
	}
	pages.Wait()
	for _, seq := range seqs {
		if parent := tr.parentOf(seq); parent != result {
			t.Errorf("the message at %d continues %d, want the result, %d", seq, parent, result)
		}
	}
}

// Only a message steps over records: a fork, which names its parent exactly, stays where it is.
func TestRecordsDoNotMoveAFork(t *testing.T) {
	tr := newTree(t)
	tr.add(llm.RoleUser, "U1", "", -1)
	answer := tr.add(llm.RoleAssistant, "A1", "", -1)
	question := tr.add(llm.RoleUser, "U2", "", -1)
	tr.record()
	fork, err := tr.s.ForkBranch(ownerCtx(), tr.convID, question, llm.RoleUser, "U2 edited")
	if err != nil {
		t.Fatal(err)
	}
	if parent := tr.parentOf(fork); parent != answer {
		t.Errorf("the edited turn continues %d, want %d", parent, answer)
	}
}
