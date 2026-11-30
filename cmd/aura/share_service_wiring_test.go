package main

import (
	"context"
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
)

type fakeShareConvSource struct {
	messages    []llm.Message
	interrupted map[int]string
}

func (fakeShareConvSource) GetForIdentity(context.Context, string, string) (conversations.Conversation, error) {
	return conversations.Conversation{}, nil
}

func (f fakeShareConvSource) LoadBranchHistory(context.Context, string, int) ([]llm.Message, map[int]string, error) {
	return f.messages, f.interrupted, nil
}

// The adapter hands the share the reason codes of the branch's interrupted rounds (migration
// 0164): without them every share made in production prints the model's English notice.
func TestShareConvAdapterKeepsTheInterruptedReasonCodes(t *testing.T) {
	source := fakeShareConvSource{
		messages:    []llm.Message{{Role: llm.RoleUser, Content: "q"}, {Role: llm.RoleAssistant, Content: "[run interrupted]"}},
		interrupted: map[int]string{1: "timeout"},
	}
	branch, err := shareConvAdapter{store: source}.LoadLatestBranch(context.Background(), "conv-1")
	if err != nil {
		t.Fatalf("LoadLatestBranch: %v", err)
	}
	if !reflect.DeepEqual(branch.Messages, source.messages) || !reflect.DeepEqual(branch.Interrupted, source.interrupted) {
		t.Fatalf("branch = %+v, want the source's messages and codes", branch)
	}
}
