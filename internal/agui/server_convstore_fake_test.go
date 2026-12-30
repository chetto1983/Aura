package agui

import (
	"context"
	"sync/atomic"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
)

// fakeConvStore is an in-memory ConversationStore: known thread ids resolve, history
// projects the seeded turns, and any other id maps to ErrConversationNotFound (the 404
// chokepoint). loadErr injects a history read failure for the error-body test.
type fakeConvStore struct {
	known map[string]bool
	// main names the threads that are somebody's main chat.
	main    map[string]bool
	titles  map[string]string
	history map[string][]llm.Message
	// turns seeds LoadDisplayTurns with a tree; a thread without it draws its history as
	// one linear branch.
	turns   map[string][]conversations.DisplayTurn
	loadErr error
	// parts seeds LoadDisplayPart; cuts are the parts it was asked for.
	parts map[string]conversations.DisplayPart
	cuts  []conversations.DisplayCut
	// latestSeq is what LatestTurnSeq reports: the turn written last. latestErr fails it.
	latestSeq int
	latestErr error
	// leafAfter is, for a turn that records follow, the last of them. leafAfterErr fails its read.
	leafAfter    map[int]int
	leafAfterErr error
	// forks counts ForkBranch calls; forkLeaf is the seq each one answers.
	forks    atomic.Int32
	forkLeaf int
	// reasonings seeds ListTurnReasoning (amendment #91 display rehydration);
	// reasoningErr injects a read failure for the fail-soft snapshot test.
	reasonings   map[string][]conversations.TurnReasoning
	reasoningErr error
	// held seeds ListHeldToolTurns: the seq of each held tool turn, by thread.
	held map[string][]int
	// interrupted seeds ListInterruptedTurns: each round that ended with no answer, by thread;
	// interruptedErr fails that read for the fail-soft snapshot test.
	interrupted    map[string][]conversations.InterruptedTurn
	interruptedErr error
	// attachments seeds ListTurnAttachments, by thread.
	attachments map[string][]conversations.TurnAttachments
}

func (f *fakeConvStore) ListHeldToolTurns(_ context.Context, id string, _ conversations.SeqSpan) ([]int, error) {
	return f.held[id], nil
}

func (f *fakeConvStore) ListInterruptedTurns(_ context.Context, id string, _ conversations.SeqSpan) ([]conversations.InterruptedTurn, error) {
	return f.interrupted[id], f.interruptedErr
}

func (f *fakeConvStore) Get(_ context.Context, id string) (conversations.Conversation, error) {
	if f.known[id] {
		title := ""
		titleSet := false
		if f.titles != nil {
			title, titleSet = f.titles[id]
		}
		kind := conversations.KindChat
		if f.main[id] {
			kind = conversations.KindMain
		}
		return conversations.Conversation{ID: id, Title: title, TitleSet: titleSet, Kind: kind}, nil
	}
	return conversations.Conversation{}, conversations.ErrConversationNotFound
}

func (f *fakeConvStore) LoadHistory(_ context.Context, id string) ([]llm.Message, error) {
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	return f.history[id], nil
}

func (f *fakeConvStore) LoadDisplayTurns(_ context.Context, id string) ([]conversations.DisplayTurn, error) {
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	if turns, ok := f.turns[id]; ok {
		return turns, nil
	}
	return linearTurns(f.history[id]), nil
}

func (f *fakeConvStore) LoadDisplayPart(_ context.Context, id string, cut conversations.DisplayCut) (conversations.DisplayPart, error) {
	f.cuts = append(f.cuts, cut)
	return f.parts[id], f.loadErr
}

func (f *fakeConvStore) ListTurnAttachments(_ context.Context, id string, _ conversations.SeqSpan) ([]conversations.TurnAttachments, error) {
	return f.attachments[id], nil
}

func (f *fakeConvStore) LoadDump(context.Context, string) (conversations.Dump, error) {
	return conversations.Dump{}, nil
}

func (f *fakeConvStore) ListTurnReasoning(_ context.Context, id string, _ conversations.SeqSpan) ([]conversations.TurnReasoning, error) {
	if f.reasoningErr != nil {
		return nil, f.reasoningErr
	}
	return f.reasonings[id], nil
}

// The CHAT-02 surface widened ConversationStore; the in-memory fake satisfies the
// new methods with no-op/zero returns so the unit suite (which only exercises Get +
// LoadHistory through /agent/run and /threads) keeps compiling. The route→method
// mapping is asserted live in conversations_api_test.go against the real store.
func (f *fakeConvStore) List(context.Context, bool) ([]conversations.Conversation, error) {
	return nil, nil
}

func (f *fakeConvStore) SearchConversationTurns(context.Context, string, int) ([]conversations.SearchResult, error) {
	return nil, nil
}

func (f *fakeConvStore) UpdateStatus(context.Context, string, string) error { return nil }

func (f *fakeConvStore) Rename(context.Context, string, string) error { return nil }

func (f *fakeConvStore) SetTitleIfNull(_ context.Context, id, title string) error {
	if f.titles == nil {
		f.titles = map[string]string{}
	}
	if _, exists := f.titles[id]; !exists {
		f.titles[id] = title
	}
	return nil
}

func (f *fakeConvStore) Delete(context.Context, string) error { return nil }

func (f *fakeConvStore) ListContextRotEvents(context.Context, string) ([]conversations.RotEvent, error) {
	return nil, nil
}

// Phase 36 owner-scoped surface. GetForIdentity mirrors Get (the fake models no ownership)
// so handleRun/handleMessages — which now resolve the thread via GetForIdentity — still find
// a known thread and 404 an unknown one. The rest are no-op success shims (rows-affected==1)
// exercised only for interface satisfaction here.
func (f *fakeConvStore) GetForIdentity(ctx context.Context, id, _ string) (conversations.Conversation, error) {
	return f.Get(ctx, id)
}

func (f *fakeConvStore) ListForIdentity(context.Context, string, bool) ([]conversations.Conversation, error) {
	return nil, nil
}

func (f *fakeConvStore) SearchConversationTurnsForIdentity(context.Context, string, string, int) ([]conversations.SearchResult, error) {
	return nil, nil
}

func (f *fakeConvStore) DeleteForIdentity(context.Context, string, string) (int64, error) {
	return 1, nil
}

func (f *fakeConvStore) UpdateStatusForIdentity(context.Context, string, string, string) (int64, error) {
	return 1, nil
}

func (f *fakeConvStore) RenameForIdentity(context.Context, string, string, string) (int64, error) {
	return 1, nil
}

func (f *fakeConvStore) SeeForIdentity(context.Context, string, string, int) (int64, error) {
	return 1, nil
}

func (f *fakeConvStore) UpdateReasoningEffortForIdentity(context.Context, string, string, string) (int64, error) {
	return 1, nil
}

func (f *fakeConvStore) EnsureMain(context.Context, string) (conversations.Conversation, error) {
	return conversations.Conversation{Kind: conversations.KindMain}, nil
}
