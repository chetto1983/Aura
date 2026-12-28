package main

import (
	"context"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/activesources"
)

// The host says which turns of the active conversation left the prompt. A header that says nothing
// readable, or none at all, as from an Aura older than this server, leaves out the whole conversation.
func TestMemoryRecallReadsWhatLeftTheActiveConversation(t *testing.T) {
	const active = "conversation-active"
	ownership := `{"result":[{"identity_id":"` + testIdentity + `","conversation_id":"` + active + `"}]}`
	source := activesources.Source{ConversationID: active, TurnID: "turn-current"}
	recall := func(t *testing.T, stretches []string, in MemoryRecallInput, sources ...activesources.Source) (MemoryRecallOutput, *recordingDB) {
		t.Helper()
		client, rec := newRecordingDB(t, ownership)
		req := recallRequestWithActiveSource(t, testIdentity, "turn-current", sources...)
		for _, stretch := range stretches {
			req.Extra.Header.Add(activesources.ReadableHeader, stretch)
		}
		_, output, err := memoryRecallHandler(singleTenant(t, client))(context.Background(), req, in)
		if err != nil {
			t.Fatalf("memory_recall: %v", err)
		}
		return output, rec
	}
	open := MemoryRecallInput{Mode: "open", ConversationID: active, AnchorSeq: 4}

	t.Run("a stretch is read", func(t *testing.T) {
		_, rec := recall(t, []string{"3-9"}, open, source)
		if len(rec.statements) != 2 {
			t.Fatalf("statements = %q, want the ownership and the page", rec.statements)
		}
		for name, want := range map[string]any{
			"excluded_conversation_id_0": active, "readable_after_0": float64(3), "readable_before_0": float64(9),
		} {
			if got := rec.params[1][name]; got != want || !strings.Contains(rec.statements[1], ":"+name) {
				t.Errorf("%s = %v, want %v bound in %q", name, got, want, rec.statements[1])
			}
		}
	})

	for name, stretches := range map[string][]string{
		"none": nil, "unreadable": {"%%%"}, "empty": {""}, "backwards": {"9-3"}, "nothing between": {"3-4"}, "twice": {"3-9", "3-9"},
	} {
		t.Run(name+" leaves out the whole conversation", func(t *testing.T) {
			output, rec := recall(t, stretches, open, source)
			if output.Reason != "active_conversation_excluded" || len(rec.statements) != 1 {
				t.Fatalf("open = %+v after %q, want it left out", output, rec.statements)
			}
			_, rec = recall(t, stretches, MemoryRecallInput{Mode: "recent"}, source)
			if last := rec.statements[1]; !strings.Contains(last, " AND conversation_id <> :excluded_conversation_id_0 ORDER BY") {
				t.Fatalf("recent = %q, want the conversation left out", last)
			}
		})
	}

	t.Run("a stretch among several conversations belongs to none", func(t *testing.T) {
		output, _ := recall(t, []string{"3-9"}, open, source,
			activesources.Source{ConversationID: "conversation-b", TurnID: "turn-current"})
		if output.Reason != "active_conversation_excluded" {
			t.Fatalf("open = %+v, want it left out", output)
		}
	})
}
