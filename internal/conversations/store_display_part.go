package conversations

// A chat that never ends is read in parts (spec 2026-12-27, section 1.6): its end first, then each
// part before it. Joined, the parts are LoadDisplayTurns, with no turn twice.

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/jackc/pgx/v5/pgtype"
)

// DisplayCut names a part: the Turns turns before the turn Before, or before the end when it is 0;
// or, with From, about Turns turns from that one on, and all of them when Turns is 0. A part begins at a
// question of the person's at or before the cut, so it holds up to twice Turns, and more when a result in
// it answers an older call. Turns, or questionReach without it, is also how far back that question is looked
// for: past that a part begins where it was cut.
type DisplayCut struct{ Before, From, Turns int }

const questionReach = 60

// DisplayPart is one part. FirstSeq is the turn it begins at, whether or not that turn is drawn, and
// what the next cut's Before names; 0 when the part holds none. Earlier says that turns stand before it,
// and Later that some follow a part which From began.
type DisplayPart struct {
	Turns          []DisplayTurn
	FirstSeq       int
	Earlier, Later bool
}

// Span is the turns behind the part, for the reads that decorate them.
func (p DisplayPart) Span() SeqSpan {
	last := p.FirstSeq
	for _, t := range p.Turns {
		last = max(last, t.SourceSeq())
	}
	return SeqSpan{From: p.FirstSeq, Before: last + 1}
}

// LoadDisplayPart returns the turns of one part, as LoadDisplayTurns returns them all.
func (s *Store) LoadDisplayPart(ctx context.Context, conversationID string, cut DisplayCut) (DisplayPart, error) {
	id, err := db.ParseUUID("conversation_id", conversationID)
	if err != nil {
		return DisplayPart{}, fmt.Errorf("load display part: %w", err)
	}
	var first int32
	var later bool
	var turns []Turn
	if err := s.scoped(ctx, func(q *sqlc.Queries) error {
		var end int32
		var pErr error
		if first, end, later, pErr = partBounds(ctx, q, id, cut); pErr != nil || first == 0 {
			return pErr
		}
		// The repair needs the turn ahead of the part, and the results between the two.
		turns, pErr = turnsWithLead(ctx, q, id, first, end)
		return pErr
	}); err != nil {
		return DisplayPart{}, fmt.Errorf("load display part %s %+v: %w", conversationID, cut, err)
	}
	if err := s.readSidecars(conversationID, turns); err != nil {
		return DisplayPart{}, fmt.Errorf("load display part: %w", err)
	}
	display, err := rebuildDisplayTurns(conversationID, turns)
	if err != nil {
		return DisplayPart{}, err
	}
	begins := slices.IndexFunc(display, func(t DisplayTurn) bool { return t.Seq >= int(first) })
	if begins < 0 {
		begins = len(display)
	}
	return DisplayPart{Turns: display[begins:], FirstSeq: int(first), Earlier: first > 1, Later: later}, nil
}

// partBounds is the turn the part begins at, 0 for none, and the one it ends before. A part ends where
// another begins, so that no call in it has its result outside.
func partBounds(ctx context.Context, q *sqlc.Queries, id pgtype.UUID, cut DisplayCut) (first, end int32, later bool, err error) {
	last, err := q.LatestTurnSeq(ctx, id)
	if err != nil {
		return 0, 0, false, err
	}
	end = last + 1
	if before := clampSeq(cut.Before); before > 0 {
		end = min(end, before)
	}
	if end <= 1 {
		return 0, 0, false, nil
	}
	turns, from := clampSeq(cut.Turns), min(clampSeq(cut.From), last)
	if from == 0 {
		first, err = partBegin(ctx, q, id, max(end-turns, 1), turns)
		return first, end, false, err
	}
	if turns == 0 {
		first, err = partBegin(ctx, q, id, from, questionReach)
		return first, end, false, err
	}
	if first, err = partBegin(ctx, q, id, from, turns); err != nil || first == 0 {
		return 0, 0, false, err
	}
	for at := from + turns; at <= last; at += turns {
		next, err := partBegin(ctx, q, id, at, turns)
		if err != nil {
			return 0, 0, false, err
		}
		if next > from {
			return first, next, true, nil
		}
	}
	return first, end, false, nil
}

// partBegin is the turn a part cut at the turn at begins with. It moves back while a result from there on
// answers a call before it: what is written outside the turn loop can stand between the two
// (toolGroupResults).
func partBegin(ctx context.Context, q *sqlc.Queries, id pgtype.UUID, at, reach int32) (int32, error) {
	for {
		turns, err := turnsWithLead(ctx, q, id, max(at-reach, 1), at+1)
		if err != nil || len(turns) == 0 {
			return 0, err
		}
		begins, err := partStart(turns, int(at-reach))
		if err != nil {
			return 0, err
		}
		first := clampSeq(turns[begins].Seq)
		owner, err := callsAnsweredFrom(ctx, q, id, first)
		if err != nil || owner == 0 {
			return first, err
		}
		at = owner
	}
}

// turnsWithLead reads the turns from from to before, with those between from and the last turn ahead of it
// that is not a tool's result.
func turnsWithLead(ctx context.Context, q *sqlc.Queries, id pgtype.UUID, from, before int32) ([]Turn, error) {
	lead, err := q.LastTurnNotAResultBefore(ctx, sqlc.LastTurnNotAResultBeforeParams{ConversationID: id, BeforeSeq: from})
	if err != nil {
		return nil, err
	}
	rows, err := q.ListTurnsBetween(ctx, sqlc.ListTurnsBetweenParams{ConversationID: id, FromSeq: lead, BeforeSeq: before})
	if err != nil {
		return nil, err
	}
	turns := make([]Turn, len(rows))
	for i, r := range rows {
		turns[i] = turnFromRow(sqlc.ListTurnsBySeqRow(r))
	}
	return turns, nil
}

// partStart is the index in turns of the one a part cut at the last of them begins with: the nearest
// question of the person's from there back to the turn reach, else the nearest turn that is not a
// tool's result. What the person wrote while Aura worked is not a question: it belongs to the turn it
// steered, whose sources are numbered together (display.TurnSources).
func partStart(turns []Turn, reach int) (int, error) {
	aside := 0
	for i, t := range slices.Backward(turns) {
		if t.Role == llm.RoleTool {
			continue
		}
		if aside == 0 {
			aside = i
		}
		if t.Seq < reach {
			break
		}
		if t.Role != llm.RoleUser {
			continue
		}
		if i == 0 {
			return i, nil
		}
		before, err := turnToMessage(turns[i-1])
		if err != nil {
			return 0, fmt.Errorf("turn %d: %w", turns[i-1].Seq, err)
		}
		if before.Role != llm.RoleTool && len(before.ToolCalls) == 0 {
			return i, nil
		}
	}
	return aside, nil
}

// callsAnsweredFrom is the turn before the turn seq whose call a turn from there on answers, 0 when there
// is none. Only the last turn that made calls can be: a later one ends the search for its results, here as
// in toolGroupResults.
func callsAnsweredFrom(ctx context.Context, q *sqlc.Queries, id pgtype.UUID, seq int32) (int32, error) {
	answered, err := q.ListAnswersFrom(ctx, sqlc.ListAnswersFromParams{ConversationID: id, FromSeq: seq})
	if err != nil || len(answered) == 0 {
		return 0, err
	}
	owners, err := q.LastCallsBefore(ctx, sqlc.LastCallsBeforeParams{ConversationID: id, BeforeSeq: seq})
	if err != nil {
		return 0, err
	}
	for _, owner := range owners {
		calls, err := decodeToolCalls(owner.ToolCalls)
		if err != nil {
			return 0, fmt.Errorf("decode the calls of turn %d: %w", owner.Seq, err)
		}
		if slices.ContainsFunc(answered, func(call string) bool { return toolCallHasID(calls, call) }) {
			return owner.Seq, nil
		}
	}
	return 0, nil
}

func clampSeq(seq int) int32 { return int32(min(max(seq, 0), math.MaxInt32)) }
