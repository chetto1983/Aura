package runner

import (
	"context"
	"iter"
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
)

type turnInput struct {
	visibleUserMsg *string
	modelUserMsg   *string
	branchLeaf     int
	// writtenAt is when the person wrote visibleUserMsg, which may have waited for the turn before.
	writtenAt time.Time
	// followOn marks a turn that runs on the request of the one before it: the branch leaf and the
	// files that request names are that message's, not this one's.
	followOn bool
	// end, when set, is told how the turn ended, and the caller answers for one that ended badly.
	end *turnEnd
}

// titleSource is what the conversation is named after: the text the person typed this
// turn. Never the model-only rewrite, and never the loaded history, whose first user-role
// turn can be the injected skills and profile block. Empty on a turn without a new
// message (resume, branch re-run), which leaves the title to the turn that had one.
func (in turnInput) titleSource() string {
	if in.visibleUserMsg == nil {
		return ""
	}
	return *in.visibleUserMsg
}

// TurnWithModelUserMessage persists visibleUserMsg as the human-facing user turn while
// sending modelUserMsg to the LLM for the active round.
func (r *Runner) TurnWithModelUserMessage(ctx context.Context, convID, visibleUserMsg, modelUserMsg string) iter.Seq2[*agent.Event, error] {
	return r.runTurn(ctx, convID, turnInput{visibleUserMsg: &visibleUserMsg, modelUserMsg: &modelUserMsg, writtenAt: time.Now()})
}

func currentRoundModelHistory(history []llm.Message, visibleUserMsg, modelUserMsg *string) []llm.Message {
	if modelUserMsg == nil || (visibleUserMsg != nil && *visibleUserMsg == *modelUserMsg) {
		return history
	}
	out := append([]llm.Message(nil), history...)
	// Index form, deliberately: slices.Backward yields a COPY of each element, so
	// assigning through the value variable writes to the copy and the slice keeps the
	// visible text. Must address out[i] to mutate.
	for i := range slices.Backward(out) {
		if visibleUserMsg != nil && out[i].Role == llm.RoleUser && out[i].Content == *visibleUserMsg {
			out[i].Content = *modelUserMsg
			return out
		}
	}
	return append(out, llm.Message{Role: llm.RoleUser, Content: *modelUserMsg})
}

// withoutMemory is history without the block the loader put in for this run: a user message
// nobody wrote, which on a resume sits in the middle of the turn.
func withoutMemory(history []llm.Message, memory *conversations.TransientContext) []llm.Message {
	if memory == nil {
		return history
	}
	return slices.DeleteFunc(slices.Clone(history), func(m llm.Message) bool {
		return m.Role == llm.RoleUser && m.Content == memory.Content
	})
}
