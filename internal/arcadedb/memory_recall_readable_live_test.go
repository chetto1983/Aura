//go:build arcadedb_integration

package arcadedb

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/activesources"
)

const (
	longChatIdentity = "identity-long-chat"
	longChatID       = "conversation-long-chat"
	longChatTurns    = 130
)

// longChat projects a chat cleared after turn 3 and loaded in the prompt from turn 9 on: only 4 to 8
// are out of the model's sight without the person having cleared them. The later turns say the word of
// turn 6 more than turn 6 does, so a recall that dropped them after its LIMIT would find nothing.
func longChat(t *testing.T, client *Client) (RecallExclusion, time.Time) {
	t.Helper()
	start := time.Now().UTC().Truncate(time.Second).Add(-3 * time.Hour)
	projection := ConversationProjection{IdentityID: longChatIdentity, ConversationID: longChatID}
	for seq := 1; seq <= longChatTurns; seq++ {
		content := fmt.Sprintf("Message %d about the garden.", seq)
		switch {
		case seq == 2:
			content = "The supplier of the saffron is Ferrari."
		case seq == 6:
			content = "We agreed with the supplier of the cardamom on forty euros."
		case seq > 8:
			content = fmt.Sprintf("Cardamom, cardamom and cardamom: supplier note %d.", seq)
		}
		projection.Turns = append(projection.Turns, ConversationTurnProjection{
			IdentityID: longChatIdentity, ConversationID: longChatID, Seq: seq,
			Role: "user", Content: content, ContentHash: conversationContentHash(content),
			OccurredAt: start.Add(time.Duration(seq) * time.Minute),
			SourceRef:  fmt.Sprintf("postgres://long-chat/turns/%d", seq),
		})
	}
	if err := client.ApplyConversationProjection(context.Background(), projection); err != nil {
		t.Fatalf("ApplyConversationProjection: %v", err)
	}
	return RecallExclusion{
		ConversationID: longChatID, Readable: activesources.Readable{After: 3, Before: 9},
	}, start
}

func recalledSeqs(result RecallResult) []int {
	var seqs []int
	for _, evidence := range result.Evidence {
		if evidence.Conversation == nil {
			continue
		}
		for _, turn := range evidence.Conversation.Turns {
			seqs = append(seqs, turn.Seq)
		}
	}
	return seqs
}

func TestMemoryRecallLive_LongChatFromInside(t *testing.T) {
	embedder := liveEmbedder(t)
	client := disposableMemoryClient(t).WithEmbedder(embedder)
	ctx := context.Background()
	active, start := longChat(t, client)
	recall := func(t *testing.T, request RecallRequest) RecallResult {
		t.Helper()
		request.IdentityID = longChatIdentity
		if request.Exclude == nil {
			request.Exclude = []RecallExclusion{active}
		}
		result, err := client.RecallMemory(ctx, request)
		if err != nil {
			t.Fatalf("recall %s: %v", request.Mode, err)
		}
		return result
	}
	want := func(t *testing.T, result RecallResult, seqs ...int) {
		t.Helper()
		if got := recalledSeqs(result); !slices.Equal(got, seqs) {
			t.Fatalf("turns = %v (%s), want %v", got, result.Reason, seqs)
		}
	}

	for _, path := range []string{retrievalPathLexical, retrievalPathHybrid} {
		t.Run(path+" search", func(t *testing.T) {
			if path == retrievalPathLexical {
				client.WithEmbedder(nil)
				defer client.WithEmbedder(embedder)
			}
			for _, query := range []string{"forty euros for the cardamom", `"cardamom"`} {
				found := recall(t, RecallRequest{Query: query, Limit: 5})
				if found.Retrieval.Path != path {
					t.Fatalf("path = %q, want %q", found.Retrieval.Path, path)
				}
				want(t, found, 4, 5, 6, 7, 8)
				if anchor := found.Evidence[0].Conversation.AnchorSeq; anchor != 6 {
					t.Fatalf("anchor = %d, want the turn that says it", anchor)
				}
			}
			for _, seq := range recalledSeqs(recall(t, RecallRequest{Query: "saffron Ferrari", Limit: 5})) {
				if !active.Readable.Has(seq) {
					t.Fatalf("turn %d came back, cleared or already in the prompt", seq)
				}
			}
		})
	}

	t.Run("a window stops at both bounds", func(t *testing.T) {
		for anchor, seqs := range map[int][]int{4: {4, 5, 6}, 8: {6, 7, 8}} {
			window, err := client.recallConversationWindow(ctx, ConversationTurnHit{
				IdentityID: longChatIdentity, ConversationID: longChatID, Seq: anchor,
			}, recallWindowRadius, []RecallExclusion{active})
			if err != nil {
				t.Fatal(err)
			}
			want(t, RecallResult{Evidence: []RecallEvidence{{Conversation: &window}}}, seqs...)
		}
	})

	t.Run("recent", func(t *testing.T) {
		want(t, recall(t, RecallRequest{Mode: RecallModeRecent}), 6, 7, 8)
	})

	t.Run("period", func(t *testing.T) {
		page := recall(t, RecallRequest{Mode: RecallModePeriod, From: start, To: start.Add(3 * time.Hour), Limit: 3})
		want(t, page, 4, 5, 6)
		page = recall(t, RecallRequest{Mode: RecallModeScroll, Cursor: page.NextCursor})
		want(t, page, 7, 8)
		if page.NextCursor != "" {
			t.Fatal("the period goes on past the last readable turn")
		}
	})

	t.Run("open and scroll", func(t *testing.T) {
		open := RecallRequest{Mode: RecallModeOpen, ConversationID: longChatID, AnchorSeq: 4, Limit: 5}
		for direction, anchor := range map[RecallDirection]int{RecallDirectionAfter: 4, RecallDirectionBefore: 8} {
			open.Direction, open.AnchorSeq = direction, anchor
			page := recall(t, open)
			want(t, page, 4, 5, 6, 7, 8)
			end := recall(t, RecallRequest{Mode: RecallModeScroll, Cursor: page.NextCursor})
			if len(end.Evidence) != 0 || end.Reason != "conversation_exhausted" || end.NextCursor != "" {
				t.Fatalf("%s past the bound = %+v, want the end", direction, end)
			}
		}
		open.Direction, open.AnchorSeq = RecallDirectionAfter, 1
		want(t, recall(t, open), 4, 5, 6, 7, 8)
		open.AnchorSeq = 9
		if loaded := recall(t, open); loaded.Reason != "active_conversation_excluded" || len(loaded.Evidence) != 0 {
			t.Fatalf("a turn in the prompt = %+v, want active_conversation_excluded", loaded)
		}
	})

	t.Run("nothing readable leaves out the whole chat", func(t *testing.T) {
		whole := []RecallExclusion{{ConversationID: longChatID}}
		open := RecallRequest{Mode: RecallModeOpen, ConversationID: longChatID, AnchorSeq: 6, Exclude: whole}
		if got := recall(t, open); got.Reason != "active_conversation_excluded" {
			t.Fatalf("open = %+v", got)
		}
		want(t, recall(t, RecallRequest{Query: "supplier of the cardamom", Exclude: whole}))
		want(t, recall(t, RecallRequest{Mode: RecallModeRecent, Exclude: whole}))
	})

	t.Run("from another chat all of it is read", func(t *testing.T) {
		other := []RecallExclusion{{ConversationID: "conversation-other", Readable: active.Readable}}
		want(t, recall(t, RecallRequest{
			Mode: RecallModeOpen, ConversationID: longChatID, AnchorSeq: 1, Limit: 4, Exclude: other,
		}), 1, 2, 3, 4)
		found := recall(t, RecallRequest{Query: `"saffron"`, Exclude: other})
		if len(found.Evidence) == 0 || !strings.Contains(fmt.Sprint(found.Evidence[0].Conversation.Turns), "saffron") {
			t.Fatalf("saffron from another chat = %+v", found)
		}
	})
}
