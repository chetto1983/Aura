//go:build db_integration

// The history in parts (spec 2026-12-27, section 1.6). Run via:
//
//	go test -tags db_integration -race ./internal/conversations -run TestDisplayPart -count=1
package conversations

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/llm"
)

// longChat stores turns at once, a minute apart, each after the one before it.
func longChat(t *testing.T, pool *pgxpool.Pool, s *Store, turns []Turn) string {
	t.Helper()
	convID := newConversation(t, s)
	begun := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	batch := &pgx.Batch{}
	for i, turn := range turns {
		var parent, calls, callID any
		if i > 0 {
			parent = i
		}
		if turn.ToolCalls != nil {
			calls = turn.ToolCalls
		}
		if turn.ToolCallID != "" {
			callID = turn.ToolCallID
		}
		batch.Queue(`INSERT INTO aura.conversation_turns
			(conversation_id, seq, role, content, tool_call_id, tool_calls, parent_seq, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			convID, i+1, turn.Role, turn.Content, callID, calls, parent, begun.Add(time.Duration(i)*time.Minute))
	}
	if err := pool.SendBatch(ownerCtx(), batch).Close(); err != nil {
		t.Fatalf("store %d turns: %v", len(turns), err)
	}
	return convID
}

func said(role, text string) Turn { return Turn{Role: role, Content: text} }

func result(call string) Turn {
	return Turn{Role: llm.RoleTool, ToolCallID: call, Content: "the result of " + call}
}

func calling(t *testing.T, ids ...string) Turn {
	t.Helper()
	calls := make([]llm.ToolCall, len(ids))
	for i, id := range ids {
		calls[i] = openCall(id, "web_fetch")
	}
	raw, err := json.Marshal(calls)
	if err != nil {
		t.Fatal(err)
	}
	return Turn{Role: llm.RoleAssistant, ToolCalls: raw}
}

// everyShape is a chat of at least size turns with the shapes the repair meets: answered and
// unanswered calls, a stray result, records and questions written between a call and its result,
// steers.
func everyShape(t *testing.T, size int) []Turn {
	t.Helper()
	pick := rand.New(rand.NewPCG(7, 11))
	var turns []Turn
	for n := 0; len(turns) < size; n++ {
		a, b := fmt.Sprintf("a%d", n), fmt.Sprintf("b%d", n)
		turns = append(turns, said(llm.RoleUser, fmt.Sprintf("question %d", n)))
		switch pick.IntN(8) {
		case 0:
			turns = append(turns, calling(t, a, b), result(b), result(a))
		case 1:
			turns = append(turns, calling(t, a, b), result(a), said(llm.RoleAssistant, "a record"), result(b))
		case 2:
			turns = append(turns, calling(t, a), said(llm.RoleAssistant, "a record"), said(llm.RoleUser, "written meanwhile"), result(a))
		case 3:
			turns = append(turns, calling(t, a))
		case 4:
			turns = append(turns, result("stray"))
		case 5:
			turns = append(turns, calling(t, a), result(a), said(llm.RoleUser, "a steer"), calling(t, b), result(b))
		case 6, 7:
			for range 5 {
				turns = append(turns, result("stray"), said(llm.RoleAssistant, "a record"))
			}
			for range 9 {
				turns = append(turns, said(llm.RoleAssistant, "a record"))
			}
		}
		turns = append(turns, said(llm.RoleAssistant, fmt.Sprintf("answer %d", n)))
	}
	return turns
}

// partsOf walks the chat from its end, n turns at a time, and joins the parts.
func partsOf(t *testing.T, s *Store, convID string, n int) (joined []DisplayTurn, parts []DisplayPart) {
	t.Helper()
	cut := DisplayCut{Turns: n}
	for {
		part, err := s.LoadDisplayPart(ownerCtx(), convID, cut)
		if err != nil {
			t.Fatalf("part %+v: %v", cut, err)
		}
		if cut.Before > 0 && part.FirstSeq >= cut.Before {
			t.Fatalf("the part before %d begins at %d", cut.Before, part.FirstSeq)
		}
		joined, parts = append(slices.Clone(part.Turns), joined...), append(parts, part)
		if !part.Earlier {
			return joined, parts
		}
		cut.Before = part.FirstSeq
	}
}

func wholeOf(t *testing.T, s *Store, convID string) []DisplayTurn {
	t.Helper()
	whole, err := s.LoadDisplayTurns(ownerCtx(), convID)
	if err != nil {
		t.Fatal(err)
	}
	return whole
}

func TestDisplayPartsJoinedAreTheWholeChat(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	turns := everyShape(t, 2000)
	convID := longChat(t, pool, s, turns)
	whole := wholeOf(t, s, convID)

	joined, parts := partsOf(t, s, convID, 60)
	if !reflect.DeepEqual(joined, whole) {
		t.Fatalf("%d parts joined hold %d turns, the whole chat %d, or not the same ones", len(parts), len(joined), len(whole))
	}
	if whole[0].CreatedAt.IsZero() {
		t.Error("the turns carry no time")
	}
	if size := len(turns) + 1 - parts[0].FirstSeq; size < 60 || size > 120 {
		t.Errorf("the end holds %d turns, want 60 to 120", size)
	}
	for i, part := range parts {
		if first := part.Turns[0]; first.Message.Role != llm.RoleUser || first.Seq != part.FirstSeq {
			t.Errorf("part %d begins at turn %d (%s), want the question at %d", i, first.Seq, first.Message.Role, part.FirstSeq)
		}
	}
}

// Every turn is a legal cut, in both directions, whatever it falls on.
func TestDisplayPartFromAndBeforeEveryTurn(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	turns := everyShape(t, 150)
	convID := longChat(t, pool, s, turns)
	whole := wholeOf(t, s, convID)
	for seq := 1; seq <= len(turns); seq++ {
		from, err := s.LoadDisplayPart(ownerCtx(), convID, DisplayCut{From: seq})
		if err != nil {
			t.Fatalf("from %d: %v", seq, err)
		}
		at := len(whole) - len(from.Turns)
		if from.FirstSeq > seq || from.FirstSeq < 1 || at < 0 || !reflect.DeepEqual(from.Turns, whole[at:]) {
			t.Fatalf("from %d begins at %d and is not the end of the whole chat", seq, from.FirstSeq)
		}
		if at > 0 && whole[at-1].SourceSeq() >= from.FirstSeq {
			t.Fatalf("from %d begins at %d and leaves out turn %d", seq, from.FirstSeq, whole[at-1].SourceSeq())
		}
		if from.Earlier != (from.FirstSeq > 1) {
			t.Fatalf("from %d begins at %d, earlier = %t", seq, from.FirstSeq, from.Earlier)
		}
		if !from.Earlier {
			continue
		}
		before, err := s.LoadDisplayPart(ownerCtx(), convID, DisplayCut{Before: from.FirstSeq, Turns: 5})
		if err != nil {
			t.Fatalf("before %d: %v", from.FirstSeq, err)
		}
		joined := append(slices.Clone(before.Turns), from.Turns...)
		if !reflect.DeepEqual(joined, whole[len(whole)-len(joined):]) {
			t.Fatalf("the part before %d does not end where the next one begins", from.FirstSeq)
		}
	}
}

// stretchesFrom walks the chat down from the turn seq, n turns at a time, and joins the stretches.
func stretchesFrom(t *testing.T, s *Store, convID string, seq, n, last int) (joined []DisplayTurn, stretches []DisplayPart) {
	t.Helper()
	for asked := seq; ; {
		part, err := s.LoadDisplayPart(ownerCtx(), convID, DisplayCut{From: asked, Turns: n})
		if err != nil {
			t.Fatalf("from %d: %v", asked, err)
		}
		next := part.Span().Before
		if part.FirstSeq > asked || next <= asked || part.Later != (next <= last) {
			t.Fatalf("the stretch from %d holds turns %d to %d of %d, later = %t", asked, part.FirstSeq, next-1, last, part.Later)
		}
		known := 0
		if len(stretches) > 0 {
			known = slices.IndexFunc(part.Turns, func(turn DisplayTurn) bool { return turn.SourceSeq() >= asked })
		}
		joined, stretches = append(joined, part.Turns[known:]...), append(stretches, part)
		if !part.Later {
			return joined, stretches
		}
		asked = next
	}
}

// A stretch holds the turn asked for and ends where another part begins, whatever it falls on.
func TestDisplayStretchesJoinedAreTheRestOfTheChat(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	turns := everyShape(t, 150)
	convID := longChat(t, pool, s, turns)
	whole := wholeOf(t, s, convID)
	for seq := 1; seq <= len(turns); seq++ {
		joined, _ := stretchesFrom(t, s, convID, seq, 7, len(turns))
		if !reflect.DeepEqual(joined, whole[len(whole)-min(len(joined), len(whole)):]) {
			t.Fatalf("the stretches from %d are not the end of the whole chat", seq)
		}
	}

	long := everyShape(t, 2000)
	convID = longChat(t, pool, s, long)
	joined, stretches := stretchesFrom(t, s, convID, 1, 60, len(long))
	if !reflect.DeepEqual(joined, wholeOf(t, s, convID)) {
		t.Error("the stretches from the first turn are not the whole chat")
	}
	for _, part := range stretches {
		if size := part.Span().Before - part.FirstSeq; size > 120 {
			t.Errorf("the stretch from %d holds %d turns, want 120 at most", part.FirstSeq, size)
		}
	}
}

// The read of the answers that follow a turn gives what a walk down the chat does, whatever it starts on.
func TestDisplayPartAnswersFromEveryTurn(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	alone := said(llm.RoleAssistant, "a result")
	withoutCalls := []Turn{said(llm.RoleUser, "q"), result("stray"), {Role: llm.RoleAssistant, ToolCalls: json.RawMessage("[]")}, result("later"), alone}
	parked := []Turn{said(llm.RoleUser, "send it"), calling(t, "parked"), alone, alone, result("parked"), said(llm.RoleAssistant, "sent")}
	for _, turns := range [][]Turn{everyShape(t, 150), withoutCalls, parked, nil} {
		id, err := db.ParseUUID("conversation_id", longChat(t, pool, s, turns))
		if err != nil {
			t.Fatal(err)
		}
		for seq := 1; seq <= len(turns)+2; seq++ {
			want := []string{}
			for _, turn := range turns[min(seq-1, len(turns)):] {
				if turn.Role == llm.RoleAssistant && len(turn.ToolCalls) > len("[]") {
					break
				}
				if turn.Role == llm.RoleTool {
					want = append(want, turn.ToolCallID)
				}
			}
			var got []string
			if err := s.scoped(ownerCtx(), func(q *sqlc.Queries) error {
				got, err = q.ListAnswersFrom(ownerCtx(), sqlc.ListAnswersFromParams{ConversationID: id, FromSeq: int32(seq)})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if slices.Sort(got); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
				t.Fatalf("from %d of %d turns = %v, want %v", seq, len(turns), got, want)
			}
		}
	}
}

func TestDisplayPartCuts(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)

	t.Run("on a tool's result", func(t *testing.T) {
		ids := make([]string, 130)
		for i := range ids {
			ids[i] = fmt.Sprintf("c%d", i)
		}
		turns := []Turn{said(llm.RoleUser, "q"), calling(t, ids...)}
		for _, id := range ids {
			turns = append(turns, result(id))
		}
		turns = append(turns, said(llm.RoleAssistant, "done"))
		part, err := s.LoadDisplayPart(ownerCtx(), longChat(t, pool, s, turns), DisplayCut{Turns: 60})
		if err != nil || part.FirstSeq != 2 || !part.Earlier || len(part.Turns) != 132 {
			t.Fatalf("part from %d, %d turns, %v; want the call at 2 with its results", part.FirstSeq, len(part.Turns), err)
		}
	})

	t.Run("weeks of results", func(t *testing.T) {
		turns := make([]Turn, 300)
		for i := range turns {
			turns[i] = said(llm.RoleAssistant, "a result")
		}
		convID := longChat(t, pool, s, turns)
		joined, parts := partsOf(t, s, convID, 60)
		if !reflect.DeepEqual(joined, wholeOf(t, s, convID)) || len(parts) != 5 || len(parts[0].Turns) != 60 {
			t.Fatalf("%d parts, the end of %d turns, want 5 of 60", len(parts), len(parts[0].Turns))
		}
	})

	t.Run("a call answered weeks later", func(t *testing.T) {
		turns := []Turn{said(llm.RoleUser, "send it"), calling(t, "parked")}
		for range 200 {
			turns = append(turns, said(llm.RoleAssistant, "a result"))
		}
		turns = append(turns, result("parked"), said(llm.RoleAssistant, "sent"), said(llm.RoleUser, "thanks"), said(llm.RoleAssistant, "you are welcome"))
		convID := longChat(t, pool, s, turns)
		part, err := s.LoadDisplayPart(ownerCtx(), convID, DisplayCut{From: 1, Turns: 60})
		if err != nil || part.Later || !reflect.DeepEqual(part.Turns, wholeOf(t, s, convID)) {
			t.Fatalf("the stretch ends at %d, later %t, %v; want the call with its result", part.Span().Before-1, part.Later, err)
		}
	})

	t.Run("the edges", func(t *testing.T) {
		empty := newConversation(t, s)
		for _, cut := range []DisplayCut{{Turns: 60}, {Before: 1, Turns: 60}, {From: 9}, {From: 9, Turns: 60}} {
			if part, err := s.LoadDisplayPart(ownerCtx(), empty, cut); err != nil || len(part.Turns) != 0 || part.FirstSeq != 0 || part.Earlier {
				t.Errorf("a chat with no turn, %+v = %+v, %v", cut, part, err)
			}
		}
		convID := longChat(t, pool, s, []Turn{said(llm.RoleSystem, "you are aura"), said(llm.RoleUser, "q"), said(llm.RoleAssistant, "a")})
		if part, err := s.LoadDisplayPart(ownerCtx(), convID, DisplayCut{Before: 1, Turns: 60}); err != nil || len(part.Turns) != 0 || part.Earlier {
			t.Errorf("before the first turn = %+v, %v; want nothing, and nothing earlier", part, err)
		}
		if part, err := s.LoadDisplayPart(ownerCtx(), convID, DisplayCut{Before: 1 << 40, Turns: 1 << 40}); err != nil || len(part.Turns) != 3 || part.Earlier {
			t.Errorf("before a turn far past the last = %+v, %v; want the whole chat", part, err)
		}
		if _, err := pool.Exec(ownerCtx(), "DELETE FROM aura.conversation_turns WHERE conversation_id = $1 AND seq < 3", convID); err != nil {
			t.Fatal(err)
		}
		if part, err := s.LoadDisplayPart(ownerCtx(), convID, DisplayCut{Before: 3, Turns: 60}); err != nil || len(part.Turns) != 0 || part.Earlier {
			t.Errorf("before a turn with none left ahead of it = %+v, %v; want nothing, and nothing earlier", part, err)
		}
		if _, err := s.LoadDisplayPart(ownerCtx(), "not-a-uuid", DisplayCut{}); err == nil {
			t.Error("a malformed id is not an error")
		}
	})

	t.Run("another person's", func(t *testing.T) {
		_, stranger := newPerson(t, pool)
		convID := longChat(t, pool, s, everyShape(t, 20))
		if part, err := s.LoadDisplayPart(stranger, convID, DisplayCut{Turns: 60}); err != nil || len(part.Turns) != 0 {
			t.Errorf("a stranger reads %d turns, %v", len(part.Turns), err)
		}
	})
}

// The reads that decorate a part take its turns alone.
func TestDisplayPartSpanBoundsTheMarks(t *testing.T) {
	s := newStore(t, migratedPool(t))
	convID, ctx := newConversation(t, s), ownerCtx()
	for range 6 {
		for _, p := range []AppendTurnParams{
			{Role: llm.RoleUser, Content: "q", AttachmentIDs: []string{uuid.NewString()}},
			{Role: llm.RoleAssistant, ToolCalls: calling(t, "c").ToolCalls},
			{Role: llm.RoleTool, ToolCallID: "c", Content: "held", Held: true},
			{Role: llm.RoleAssistant, Content: "stopped", Reasoning: "r", Interrupted: InterruptedStopped},
		} {
			p.ConversationID = convID
			if err := s.AppendTurn(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
	}
	part, err := s.LoadDisplayPart(ctx, convID, DisplayCut{Before: 17, Turns: 8})
	if err != nil || part.Span() != (SeqSpan{From: 9, Before: 17}) {
		t.Fatalf("span = %+v, %v; want 9 to 17", part.Span(), err)
	}
	reasoning, rErr := s.ListTurnReasoning(ctx, convID, part.Span())
	files, fErr := s.ListTurnAttachments(ctx, convID, part.Span())
	held, hErr := s.ListHeldToolTurns(ctx, convID, part.Span())
	interrupted, iErr := s.ListInterruptedTurns(ctx, convID, part.Span())
	if err := errors.Join(rErr, fErr, hErr, iErr); err != nil {
		t.Fatal(err)
	}
	if len(reasoning) != 2 || reasoning[0].Seq != 12 || len(files) != 2 || files[0].Seq != 9 ||
		!slices.Equal(held, []int{11, 15}) || len(interrupted) != 2 || interrupted[1].Seq != 16 {
		t.Errorf("the marks of turns 9 to 16 = %+v, %+v, %v, %+v", reasoning, files, held, interrupted)
	}
}
