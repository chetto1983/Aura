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
// or, with From, everything from that turn on. A part begins at a question of the person's at or
// before the cut, so it holds up to twice Turns, and more when a result in it answers an older call.
// Turns is also how far back that question is looked for, with From too: past that a part begins where it was cut.
type DisplayCut struct{ Before, From, Turns int }

// DisplayPart is one part. FirstSeq is the turn it begins at, whether or not that turn is drawn, and
// what the next cut's Before names; 0 when the part holds none. Earlier says that turns stand before it.
type DisplayPart struct {
	Turns    []DisplayTurn
	FirstSeq int
	Earlier  bool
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
	var first int
	var turns []Turn
	if err := s.scoped(ctx, func(q *sqlc.Queries) error {
		var pErr error
		first, turns, pErr = partTurns(ctx, q, id, cut)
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
	// The turns ahead of the first one were read for the repair alone.
	begins := slices.IndexFunc(display, func(t DisplayTurn) bool { return t.Seq >= first })
	if begins < 0 {
		begins = len(display)
	}
	return DisplayPart{Turns: display[begins:], FirstSeq: first, Earlier: first > 1}, nil
}

// partTurns reads the rows of a part, with those before it that its repair needs, and the turn the
// part begins at. It moves the beginning back while a result in the part answers a call before it:
// what is written outside the turn loop can stand between the two (toolGroupResults).
func partTurns(ctx context.Context, q *sqlc.Queries, id pgtype.UUID, cut DisplayCut) (int, []Turn, error) {
	last, err := q.LatestTurnSeq(ctx, id)
	if err != nil {
		return 0, nil, err
	}
	end := last + 1
	if before := clampSeq(cut.Before); before > 0 {
		end = min(end, before)
	}
	if end <= 1 {
		return 0, nil, nil
	}
	reach := clampSeq(cut.Turns)
	at := min(clampSeq(cut.From), last)
	if at == 0 {
		at = max(end-reach, 1)
	}
	for {
		lead, err := q.LastTurnNotAResultBefore(ctx, sqlc.LastTurnNotAResultBeforeParams{ConversationID: id, BeforeSeq: max(at-reach, 1)})
		if err != nil {
			return 0, nil, err
		}
		rows, err := q.ListTurnsBetween(ctx, sqlc.ListTurnsBetweenParams{ConversationID: id, FromSeq: lead, BeforeSeq: end})
		if err != nil {
			return 0, nil, err
		}
		turns := make([]Turn, len(rows))
		for i, r := range rows {
			turns[i] = turnFromRow(sqlc.ListTurnsBySeqRow(r))
		}
		if len(turns) == 0 {
			return 0, nil, nil
		}
		begins, err := partStart(turns, int(at), int(at-reach))
		if err != nil {
			return 0, nil, err
		}
		owner, err := callsAnsweredFrom(ctx, q, id, turns[begins:])
		if err != nil {
			return 0, nil, err
		}
		if owner == 0 {
			first := turns[begins].Seq
			for begins > 0 && turns[begins-1].Role == llm.RoleTool {
				begins--
			}
			return first, turns[max(begins-1, 0):], nil
		}
		at = owner
	}
}

// partStart is the index in turns of the one a part cut at the turn at begins with: the nearest
// question of the person's from there back to the turn reach, else the nearest turn that is not a
// tool's result. What the person wrote while Aura worked is not a question: it belongs to the turn it
// steered, whose sources are numbered together (display.TurnSources).
func partStart(turns []Turn, at, reach int) (int, error) {
	aside := 0
	for i, t := range slices.Backward(turns) {
		if t.Seq > at || t.Role == llm.RoleTool {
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

// callsAnsweredFrom is the turn before the part whose call a turn of the part answers, 0 when there is
// none. Only the last turn that made calls can be: a later one ends the search for its results, here as
// in toolGroupResults.
func callsAnsweredFrom(ctx context.Context, q *sqlc.Queries, id pgtype.UUID, part []Turn) (int32, error) {
	results, err := resultsAhead(part)
	if err != nil || len(results) == 0 {
		return 0, err
	}
	owners, err := q.LastCallsBefore(ctx, sqlc.LastCallsBeforeParams{ConversationID: id, BeforeSeq: clampSeq(part[0].Seq)})
	if err != nil {
		return 0, err
	}
	for _, owner := range owners {
		calls, err := decodeToolCalls(owner.ToolCalls)
		if err != nil {
			return 0, fmt.Errorf("decode the calls of turn %d: %w", owner.Seq, err)
		}
		if slices.ContainsFunc(results, func(result string) bool { return toolCallHasID(calls, result) }) {
			return owner.Seq, nil
		}
	}
	return 0, nil
}

// resultsAhead lists the calls that turns answer before one of them makes calls of its own.
func resultsAhead(turns []Turn) ([]string, error) {
	var results []string
	for _, t := range turns {
		m, err := turnToMessage(t)
		if err != nil {
			return nil, fmt.Errorf("turn %d: %w", t.Seq, err)
		}
		if len(m.ToolCalls) > 0 {
			break
		}
		if m.Role == llm.RoleTool {
			results = append(results, m.ToolCallID)
		}
	}
	return results, nil
}

func clampSeq(seq int) int32 { return int32(min(max(seq, 0), math.MaxInt32)) }
