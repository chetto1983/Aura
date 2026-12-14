package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
)

func TestNoMountedWhatsAppRefusesTheScheduledDraft(t *testing.T) {
	t.Parallel()
	drafts := scheduledMessageDrafts{reg: tools.NewRegistry()}
	_, err := drafts.CreateScheduledMessageDraft(context.Background(), tools.ScheduledMessageDraft{
		ConversationID: "conv", ToolCallID: "call", TaskID: "task", Channel: "whatsapp",
		Args: json.RawMessage(`{"recipient":"10000000000","message":"hi"}`), SendAt: time.Now().Add(time.Hour),
	})
	if err == nil || !strings.Contains(err.Error(), "WhatsApp is not connected") {
		t.Fatalf("err = %v, want WhatsApp is not connected", err)
	}
}

// A scheduled message is WhatsApp only: a mail later is the mail tool's send_at (plan
// 2026-12-14, decision 15), so a draft asked for on email is refused even with a PIM send tool
// mounted.
func TestScheduledMessageChannelsWhatsAppOnly(t *testing.T) {
	t.Parallel()
	if len(scheduledMessageChannels) != 1 || scheduledMessageChannels["whatsapp"].recipe != "recipe:whatsapp" {
		t.Fatalf("scheduledMessageChannels = %v, want whatsapp only", scheduledMessageChannels)
	}
	mounted := tools.NewRegistry()
	mounted.Register(&recipeTool{name: "calendar__send_email", recipe: "recipe:calendar", tool: "send_email"})
	_, err := (scheduledMessageDrafts{reg: mounted}).CreateScheduledMessageDraft(context.Background(), tools.ScheduledMessageDraft{
		ConversationID: "conv", ToolCallID: "call", TaskID: "task", Channel: "email",
		Args: json.RawMessage(`{"to":["someone@example.com"],"subject":"Hi","body":"Text"}`), SendAt: time.Now().Add(time.Hour),
	})
	if err == nil || !strings.Contains(err.Error(), `unknown channel "email"`) {
		t.Fatalf("err = %v, want the unknown-channel refusal", err)
	}
}

// The agent parks only a registered tool that is a HostReviewer, or a CallReviewer for a
// foreign cancel, and only the live tool has somewhere to put a draft.
func TestTheRegisteredTaskToolIsHostReviewed(t *testing.T) {
	t.Parallel()
	reg := tools.NewRegistry()
	live := newTaskTool(newCronTaskStore(nil, nil), nil, "", reg, nil)
	if live.MessageDrafts == nil {
		t.Fatal("the live task tool has no drafts seam")
	}
	reg.Register(live)
	registered, ok := reg.Get("task")
	if !ok {
		t.Fatal("task is not registered")
	}
	if _, ok := registered.(tools.HostReviewer); !ok {
		t.Fatal("the registered task tool is not a HostReviewer")
	}
	if _, ok := registered.(tools.CallReviewer); !ok {
		t.Fatal("the registered task tool is not a CallReviewer")
	}
	if got := newTaskTool(nil, nil, "", nil, nil); got.MessageDrafts != nil {
		t.Fatal("the pool-free task tool carries a drafts seam")
	}
}
