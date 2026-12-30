package main

import (
	"context"
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
)

type fakeShareConvSource struct {
	kind        string
	messages    []llm.Message
	interrupted map[int]string
}

func (f fakeShareConvSource) GetForIdentity(context.Context, string, string) (conversations.Conversation, error) {
	return conversations.Conversation{Kind: f.kind}, nil
}

func (f fakeShareConvSource) LoadBranchHistory(context.Context, string, int) ([]llm.Message, map[int]string, error) {
	return f.messages, f.interrupted, nil
}

// The share refuses the main chat by what this adapter says of it.
func TestShareConvAdapterTellsTheMainChat(t *testing.T) {
	for kind, want := range map[string]bool{conversations.KindMain: true, conversations.KindChat: false} {
		meta, err := shareConvAdapter{store: fakeShareConvSource{kind: kind}}.GetForIdentity(context.Background(), "conv-1", "ada")
		if err != nil || meta.Main != want {
			t.Errorf("a %s chat = %+v, %v; want main %v", kind, meta, err, want)
		}
	}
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
