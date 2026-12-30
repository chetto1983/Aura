package agui

import (
	"context"
	"errors"
	"net/http"

	"github.com/chetto1983/aura/internal/runner"
)

// conversationClearer is the /clear seam; *runner.Runner satisfies it.
type conversationClearer interface {
	ClearConversation(ctx context.Context, conversationID string) (int, error)
}

type clearDTO struct {
	// ClearedSeq is the turn the line stands after, 0 in a chat with none.
	ClearedSeq int `json:"cleared_seq"`
}

// handleClearConversation is the composer's /clear: from the next message the model reads nothing said
// before in the chat. A run that goes on, or is about to from the answer to a card, is 409, and a card
// that waits 423: the page has words for each. Neither changes anything.
func (s *Server) handleClearConversation(w http.ResponseWriter, r *http.Request) {
	clearer, ok := s.run.(conversationClearer)
	if !ok {
		http.Error(w, "clear unavailable", http.StatusServiceUnavailable)
		return
	}
	id, ok := s.ownedConversation(w, r)
	if !ok {
		return
	}
	ctx := scopedCtx(r.Context())
	unlock, free := s.run.TryLockThread(ctx, id)
	if !free {
		http.Error(w, runner.ErrThreadBusy.Error(), http.StatusConflict)
		return
	}
	defer unlock()
	if last := s.lastAnswer(ctx, id); last != nil && !last.wentOn.Load() {
		http.Error(w, runner.ErrThreadBusy.Error(), http.StatusConflict)
		return
	}
	seq, err := clearer.ClearConversation(runner.WithThreadLockHeld(ctx), id)
	switch {
	case errors.Is(err, runner.ErrThreadBusy):
		http.Error(w, runner.ErrThreadBusy.Error(), http.StatusConflict)
	case errors.Is(err, runner.ErrCardWaiting):
		http.Error(w, runner.ErrCardWaiting.Error(), http.StatusLocked)
	case err != nil:
		writeStoreErr(w, err)
	default:
		writeJSON(w, clearDTO{ClearedSeq: seq})
	}
}
