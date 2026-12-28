//go:build db_integration

package conversations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

// clearedChat is a chat of the person's, told turn by turn.
type clearedChat struct {
	t   *testing.T
	s   *Store
	ctx context.Context
	id  string
}

func newClearedChat(t *testing.T) clearedChat {
	t.Helper()
	s := newStore(t, migratedPool(t))
	return clearedChat{t: t, s: s, ctx: ownerCtx(), id: newConversation(t, s)}
}

func (c clearedChat) say(role, content string) int {
	c.t.Helper()
	return c.append(AppendTurnParams{Role: role, Content: content})
}

func (c clearedChat) append(p AppendTurnParams) int {
	c.t.Helper()
	p.ConversationID = c.id
	seq, err := c.s.AppendTurnSeq(c.ctx, p)
	if err != nil {
		c.t.Fatal(err)
	}
	return seq
}

func (c clearedChat) clear() int {
	c.t.Helper()
	seq, err := c.s.Clear(c.ctx, c.id)
	if err != nil {
		c.t.Fatal(err)
	}
	return seq
}

func (c clearedChat) fork(diverge int, role, content string) int {
	c.t.Helper()
	seq, err := c.s.ForkBranch(c.ctx, c.id, diverge, role, content)
	if err != nil {
		c.t.Fatal(err)
	}
	return seq
}

// wantRead wants the words the model gets on the path that ends at leaf (0: the turn written last).
func (c clearedChat) wantRead(step string, leaf int, cfg ContextConfig, want ...string) {
	c.t.Helper()
	history, err := c.s.LoadManagedHistory(c.ctx, c.id, leaf, cfg)
	if err != nil {
		c.t.Fatalf("%s: %v", step, err)
	}
	var got []string
	for _, m := range history {
		got = append(got, m.Content)
	}
	if !slices.Equal(got, want) {
		c.t.Errorf("%s: the model reads %q, want %q", step, got, want)
	}
}

var roomy = ContextConfig{ContextWindow: 1_000_000, MaxOutputTokens: 32_000}

func TestAfterAClearTheModelReadsOnlyWhatFollows(t *testing.T) {
	c := newClearedChat(t)
	c.append(AppendTurnParams{Seq: 1, Role: llm.RoleSystem, Content: "you are aura"})
	c.say(llm.RoleUser, "la parola è zafferano")
	c.append(AppendTurnParams{Role: llm.RoleAssistant, ToolCalls: []byte(`[{"id":"c1","type":"function","function":{"name":"shell","arguments":"{}"}}]`)})
	c.append(AppendTurnParams{Role: llm.RoleTool, ToolCallID: "c1", Content: "un risultato"})
	c.say(llm.RoleAssistant, "zafferano, certo")
	if err := c.s.SaveCompaction(c.ctx, c.id, "", Compaction{Summary: "si parla di zafferano", CoversThroughSeq: 2}); err != nil {
		t.Fatal(err)
	}
	c.append(AppendTurnParams{Role: llm.RoleAssistant, Content: "un rapporto di stanotte", DeliveryKey: "run:1"})
	before, err := c.s.LoadDisplayTurns(c.ctx, c.id)
	if err != nil {
		t.Fatal(err)
	}

	if got := c.clear(); got != 6 {
		t.Fatalf("the clear stands after turn %d, want 6", got)
	}
	cfg := roomy
	cfg.AlwaysBlock = "le skill e il profilo"
	cfg.TransientContext = &TransientContext{Content: "la memoria", BeforeCurrentUser: true}
	c.say(llm.RoleUser, "che parola ti ho detto?")
	c.wantRead("the next message", 0, cfg, "you are aura", "le skill e il profilo", "la memoria", "che parola ti ho detto?")
	c.say(llm.RoleAssistant, "non la so")
	c.say(llm.RoleUser, "va bene")
	c.wantRead("the one after", 0, cfg, "you are aura", "le skill e il profilo", "che parola ti ho detto?", "non la so", "la memoria", "va bene")

	after, err := c.s.LoadDisplayTurns(c.ctx, c.id)
	if err != nil || len(after) != len(before)+3 {
		t.Errorf("the person sees %d turns, %v; want the %d of before and 3", len(after), err, len(before))
	}
	if hits, err := c.s.SearchConversationTurnsForIdentity(c.ctx, "zafferano", localID, 100); err != nil ||
		!slices.ContainsFunc(hits, func(h SearchResult) bool { return h.ConversationID == c.id }) {
		t.Errorf("the search finds %+v, %v; want the word said before the clear", hits, err)
	}
	if dump, err := c.s.LoadDump(c.ctx, c.id); err != nil || len(dump.Turns) != 9 {
		t.Errorf("the export has %d turns, %v; want 9", len(dump.Turns), err)
	}
}

func TestClearTwiceAndOnAnEmptyChat(t *testing.T) {
	c := newClearedChat(t)
	if got := c.clear(); got != 0 {
		t.Errorf("a clear of an empty chat stands after turn %d, want none", got)
	}
	c.say(llm.RoleUser, "uno")
	c.wantRead("a chat cleared while empty", 0, roomy, "uno")
	first, second := c.clear(), c.clear()
	if first != 1 || second != 1 {
		t.Errorf("two clears stand after %d and %d, want 1 and 1", first, second)
	}
	c.wantRead("a run with no message, when Aura wakes by herself", 0, roomy)
	c.say(llm.RoleUser, "due")
	c.clear()
	c.say(llm.RoleUser, "tre")
	c.wantRead("after another clear", 0, roomy, "tre")
}

// No branch goes back before the clear, wherever the person takes it from.
func TestNoBranchGoesBackBeforeTheClear(t *testing.T) {
	c := newClearedChat(t)
	c.say(llm.RoleUser, "Q1")
	c.say(llm.RoleAssistant, "A1")
	second := c.say(llm.RoleUser, "Q2")
	last := c.say(llm.RoleAssistant, "A2")
	c.clear()
	third := c.say(llm.RoleUser, "Q3")
	answer := c.say(llm.RoleAssistant, "A3")

	c.wantRead("another answer to a question after the line", c.fork(answer, llm.RoleAssistant, ""), roomy, "Q3")
	c.wantRead("an edit after the line", c.fork(third, llm.RoleUser, "Q3 bis"), roomy, "Q3 bis")
	c.wantRead("an edit before the line", c.fork(second, llm.RoleUser, "Q2 bis"), roomy, "Q2 bis")
	c.wantRead("another answer to a question before the line", c.fork(last, llm.RoleAssistant, ""), roomy, "Q2")
	stale := c.append(AppendTurnParams{Role: llm.RoleUser, Content: "da una pagina rimasta indietro", ParentSeq: &second})
	c.wantRead("a message from a page that has not seen the line", stale, roomy, "da una pagina rimasta indietro")
}

// Another answer to a question older than the clear reads that question until it is over: a card in it
// stores turns after the anchor.
func TestAnotherAnswerKeepsItsQuestionAcrossACard(t *testing.T) {
	c := newClearedChat(t)
	c.say(llm.RoleUser, "Q1")
	c.say(llm.RoleAssistant, "A1")
	c.say(llm.RoleUser, "Q2")
	last := c.say(llm.RoleAssistant, "A2")
	c.clear()
	anchor := c.fork(last, llm.RoleAssistant, "")
	c.wantRead("the answer begins", anchor, roomy, "Q2")
	call := c.append(AppendTurnParams{Role: llm.RoleAssistant, ParentSeq: &anchor,
		ToolCalls: []byte(`[{"id":"k1","type":"function","function":{"name":"ask_user","arguments":"{}"}}]`)})
	reply := c.append(AppendTurnParams{Role: llm.RoleTool, ToolCallID: "k1", Content: "Anna Rossi", ParentSeq: &call})
	c.wantRead("the answer goes on after its card", reply, roomy, "Q2", "", "Anna Rossi")
	done := c.append(AppendTurnParams{Role: llm.RoleAssistant, Content: "A2 bis", ParentSeq: &reply})
	next := c.append(AppendTurnParams{Role: llm.RoleUser, Content: "Q3", ParentSeq: &done})
	c.wantRead("the next message", next, roomy, "", "Anna Rossi", "A2 bis", "Q3")

	c.clear()
	later := c.append(AppendTurnParams{Role: llm.RoleUser, Content: "Q4", ParentSeq: &next})
	c.wantRead("after a second clear", later, roomy, "Q4")
}

// A clear after an answer that was cut off as it began clears its question too.
func TestAClearAfterAnAnswerCutOffForgetsItsQuestion(t *testing.T) {
	c := newClearedChat(t)
	c.say(llm.RoleUser, "zafferano")
	anchor := c.fork(c.say(llm.RoleAssistant, "zafferano sia"), llm.RoleAssistant, "")
	c.clear()
	c.wantRead("Aura wakes by herself", anchor, roomy)
}

// A later summary speaks only of what followed the clear, and does not take its place.
func TestALaterSummaryKeepsTheClear(t *testing.T) {
	c := newClearedChat(t)
	c.say(llm.RoleUser, "zafferano")
	c.say(llm.RoleAssistant, "zafferano sia")
	if err := c.s.SaveCompaction(c.ctx, c.id, "", Compaction{Summary: "zafferano", CoversThroughSeq: 1}); err != nil {
		t.Fatal(err)
	}
	c.clear()
	var edited int
	for i := range 40 {
		seq := c.say(llm.RoleUser, fmt.Sprintf("domanda %d %s", i, strings.Repeat("lorem ipsum dolor ", 40)))
		if i == 3 {
			edited = seq
		}
		c.say(llm.RoleAssistant, fmt.Sprintf("risposta %d %s", i, strings.Repeat("sit amet consectetur ", 40)))
	}
	c.say(llm.RoleUser, "ultima")
	sum := &recordingSummarizer{text: "un riassunto"}
	for range 2 {
		history, err := c.s.LoadManagedHistory(c.ctx, c.id, 0, compactingConfig(sum))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(history[0].Content, "un riassunto") {
			t.Errorf("the model reads %.80q first, want the summary", history[0].Content)
		}
	}
	if sum.calls != 1 || strings.Contains(sum.read, "zafferano") || strings.Contains(sum.read, "summary_of_still_earlier_turns") {
		t.Errorf("%d summaries, from %.120q; want one, kept, of only what followed the clear", sum.calls, sum.read)
	}
	fork := c.fork(edited, llm.RoleUser, "modificata")
	history, err := c.s.LoadManagedHistory(c.ctx, c.id, fork, roomy)
	if err != nil || len(history) != 7 || !strings.HasPrefix(history[0].Content, "domanda 0") {
		t.Errorf("an edit under the summary reads %d messages, %v; want 7 from the first after the clear", len(history), err)
	}
}

// A summary asked for before the clear and written after it is not read, and leaves no mark.
func TestASummaryOfBeforeTheClearIsNotRead(t *testing.T) {
	c := newClearedChat(t)
	for i := range 3 {
		c.say(llm.RoleUser, fmt.Sprintf("Q%d", i))
		c.say(llm.RoleAssistant, fmt.Sprintf("A%d", i))
	}
	c.clear()
	if err := c.s.SaveCompaction(c.ctx, c.id, "", Compaction{Summary: "finito dopo", CoversThroughSeq: 4}); err != nil {
		t.Fatal(err)
	}
	c.say(llm.RoleUser, "Q")
	c.wantRead("the next message", 0, roomy, "Q")
	if got, found, err := c.s.LoadPathCompaction(c.ctx, c.id, 0); err != nil || found {
		t.Errorf("the page marks %+v, %v; want no summary, none is read", got, err)
	}
	if _, err := c.s.Compact(c.ctx, c.id, 0, compactingConfig(&fixedSummarizer{text: "x"})); !errors.Is(err, ErrNothingToCompact) {
		t.Errorf("/compact right after /clear = %v, want nothing to compact", err)
	}
}

func TestTheFillOfAClearedChatIsNotKnownUntilTheNextAnswer(t *testing.T) {
	c := newClearedChat(t)
	want := func(step string, seq int, fill int64) {
		t.Helper()
		conv, err := c.s.GetForIdentity(c.ctx, c.id, localID)
		if err != nil || conv.LastInputTokens != fill || conv.ClearedSeq != seq {
			t.Errorf("%s: %d tokens, cleared after %d, %v; want %d after %d", step, conv.LastInputTokens, conv.ClearedSeq, err, fill, seq)
		}
	}
	c.append(AppendTurnParams{Role: llm.RoleAssistant, Content: "A", InputTokens: 900, ContextTokens: 800})
	want("before", 0, 800)
	c.clear()
	want("cleared", 1, 0)
	c.append(AppendTurnParams{Role: llm.RoleAssistant, Content: "B", InputTokens: 90, ContextTokens: 80})
	want("after an answer", 1, 80)
	if _, err := c.s.UpdateReasoningEffortForIdentity(c.ctx, c.id, localID, "high"); err != nil {
		t.Fatal(err)
	}
	want("after the effort was changed", 1, 80)
	c.clear()
	conv, err := c.s.GetForIdentity(c.ctx, c.id, localID)
	if err != nil || conv.ReasoningEffort != "high" || conv.TotalInputTokens != 990 {
		t.Errorf("effort %q, %d tokens in all, %v; want high and 990", conv.ReasoningEffort, conv.TotalInputTokens, err)
	}
}

func TestDevicesClearWhileTurnsAreWritten(t *testing.T) {
	c := newClearedChat(t)
	c.say(llm.RoleUser, "uno")
	var devices sync.WaitGroup
	for i := range 8 {
		devices.Go(func() {
			if i%4 == 0 {
				if err := c.s.AppendTurn(c.ctx, AppendTurnParams{ConversationID: c.id, Role: llm.RoleAssistant, Content: "x"}); err != nil {
					t.Error(err)
				}
				return
			}
			if seq, err := c.s.Clear(c.ctx, c.id); err != nil || seq < 1 {
				t.Errorf("clear = %d, %v", seq, err)
			}
		})
	}
	devices.Wait()
	if got := c.clear(); got != 3 {
		t.Errorf("the last clear stands after turn %d, want 3", got)
	}
}

func TestAStrangerClearsNothing(t *testing.T) {
	c := newClearedChat(t)
	c.say(llm.RoleUser, "uno")
	_, stranger := newPerson(t, c.s.pool)
	if got, err := c.s.Clear(stranger, c.id); err != nil || got != 0 {
		t.Errorf("a stranger's clear = %d, %v; want nothing", got, err)
	}
	c.say(llm.RoleAssistant, "due")
	c.wantRead("the owner's chat", 0, roomy, "uno", "due")
}

// recordingSummarizer answers with one summary and keeps what it was given.
type recordingSummarizer struct {
	text, read string
	calls      int
}

func (r *recordingSummarizer) Summarize(_ context.Context, rounds []llm.Message) (string, error) {
	r.calls++
	for _, m := range rounds {
		r.read += m.Content + "\n"
	}
	return r.text, nil
}
