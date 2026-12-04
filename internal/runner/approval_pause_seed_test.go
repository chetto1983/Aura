package runner

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
)

// seedApprovalPause commits an approval pause and the assistant ask_user turn its answer replies
// to, through CommitPause, as flushPause does, without the presentation strip pauseResumeContext
// applies: no caller passes a card. It stands for a pause an earlier version of Aura left behind.
func seedApprovalPause(ctx context.Context, r *Runner, convID, question string, resumeContext json.RawMessage, allowed []string) (string, error) {
	resumeContext, err := ResumeContextWithDecisionPolicy(resumeContext, allowed)
	if err != nil {
		return "", err
	}
	ai := &agent.AwaitingInput{Question: question, Kind: "approval", ToolCallID: uuid.NewString(), ResumeContext: resumeContext}
	toolCalls, err := assistantAskUserToolCalls([]*agent.AwaitingInput{ai})
	if err != nil {
		return "", err
	}
	token, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	turn := conversations.AppendTurnParams{ConversationID: convID, Role: llm.RoleAssistant, ToolCalls: toolCalls}
	pause := askuser.InsertParams{
		Token: token.String(), ConversationID: convID, Kind: ai.Kind, Question: question,
		ToolCallID: ai.ToolCallID, ResumeContext: resumeContext,
	}
	return token.String(), r.resumeCommitter.CommitPause(ctx, turn, []askuser.InsertParams{pause}, nil)
}
