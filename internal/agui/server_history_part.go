package agui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// A chat that never ends is served in parts (spec 2026-12-27, section 1.6): ?turns=N is its end,
// ?before=<seq>&turns=N the part before a turn, ?from=<seq> everything from one on and ?from=<seq>&turns=N
// a stretch from there, with later: true when more follows. A part begins at the question its first turn
// belongs to, when that is near. Those answers add firstSeq, earlier and each message's createdAt. Without
// parameters the answer is the whole chat as it was before the parts, byte for byte.

const (
	historyPartTurns    = 60
	historyPartMaxTurns = 500
)

// historyCut reads the part the request asks for, nil when it asks for the whole chat.
func historyCut(q url.Values) (*conversations.DisplayCut, error) {
	cut := &conversations.DisplayCut{}
	asked := false
	for name, into := range map[string]*int{"before": &cut.Before, "from": &cut.From, "turns": &cut.Turns} {
		if !q.Has(name) {
			continue
		}
		n, err := strconv.ParseInt(q.Get(name), 10, 32)
		if err != nil || n < 1 {
			return nil, fmt.Errorf("%s must be a positive number", name)
		}
		asked, *into = true, int(n)
	}
	switch {
	case !asked:
		return nil, nil
	case cut.Before > 0 && cut.From > 0:
		return nil, errors.New("before and from exclude each other")
	case cut.Turns > historyPartMaxTurns:
		return nil, fmt.Errorf("turns must be at most %d", historyPartMaxTurns)
	case cut.Turns == 0 && cut.From == 0:
		cut.Turns = historyPartTurns
	}
	return cut, nil
}

// loadHistoryPart reads the turns of the part, or of the whole chat for a nil cut.
func (s *Server) loadHistoryPart(ctx context.Context, threadID string, cut *conversations.DisplayCut) (conversations.DisplayPart, error) {
	if cut == nil {
		turns, err := s.conv.LoadDisplayTurns(ctx, threadID)
		return conversations.DisplayPart{Turns: turns}, err
	}
	return s.conv.LoadDisplayPart(ctx, threadID, *cut)
}

// historyFacts reads the ledger's rows of the turns shown. Fail-soft: without them the snapshot has no
// MCP displays and no outcomes.
func (s *Server) historyFacts(ctx context.Context, threadID string, cut *conversations.DisplayCut, turns []conversations.DisplayTurn) []toolinvocations.Event {
	if s.toolInvocations == nil {
		return nil
	}
	read := func() ([]toolinvocations.Event, error) { return s.toolInvocations.ListByConversation(ctx, threadID) }
	if cut != nil {
		var calls []string
		for _, t := range turns {
			for _, c := range t.Message.ToolCalls {
				calls = append(calls, c.ID)
			}
		}
		read = func() ([]toolinvocations.Event, error) { return s.toolInvocations.ListByCalls(ctx, threadID, calls) }
	}
	facts, err := read()
	if err != nil {
		warnSnapshotRead("agui: list tool invocations (serving snapshot without MCP displays)", threadID, err)
		return nil
	}
	return facts
}

// showPart adds to the snapshot the place of its part and the time of each message.
func (snap *displaySnapshotEvent) showPart(part conversations.DisplayPart) {
	snap.FirstSeq, snap.Earlier, snap.Later = &part.FirstSeq, &part.Earlier, part.Later
	for i := range snap.Messages {
		if m := &snap.Messages[i]; !m.at.IsZero() {
			m.CreatedAt = m.at.UTC().Format(time.RFC3339)
		}
	}
}
