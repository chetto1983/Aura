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

	t.Run("what is only in the prompt is not called missing", func(t *testing.T) {
		whole := []RecallExclusion{{ConversationID: longChatID}}
		loaded := RecallRequest{Mode: RecallModePeriod, From: start.Add(time.Hour), To: start.Add(2 * time.Hour)}
		nothing := RecallRequest{Mode: RecallModePeriod, From: start.Add(-2 * time.Hour), To: start.Add(-time.Hour)}
		for name, test := range map[string]struct {
			request RecallRequest
			reason  string
		}{
			"a period in the prompt":    {loaded, "active_conversation_excluded"},
			"an empty period":           {nothing, "no_conversations_in_period"},
			"recent, with no other one": {RecallRequest{Mode: RecallModeRecent, Exclude: whole}, "active_conversation_excluded"},
		} {
			got := recall(t, test.request)
			if len(got.Evidence) != 0 || !got.Abstained || got.Reason != test.reason {
				t.Errorf("%s = %+v, want %s", name, got, test.reason)
			}
		}
		elsewhere, err := client.RecallMemory(ctx, RecallRequest{
			IdentityID: "identity-with-no-chat", Mode: RecallModeRecent, Exclude: whole,
		})
		if err != nil || elsewhere.Reason != "no_recent_conversations" {
			t.Errorf("a person with no chat = %+v, %v; want no_recent_conversations", elsewhere, err)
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

// The main chat never ends and has nearly all the last turns, yet "recent" is a list of the person's
// chats: it counts for one, by its last turn that can be read.
func TestMemoryRecallLive_RecentListsTheChats(t *testing.T) {
	client := disposableMemoryClient(t)
	ctx := context.Background()
	active, start := longChat(t, client)
	for chat, minute := range map[string]int{"conversation-before": 3, "conversation-between": 7, "conversation-after": 100} {
		projection := ConversationProjection{IdentityID: longChatIdentity, ConversationID: chat}
		for seq := 1; seq <= 25; seq++ {
			content := fmt.Sprintf("Message %d.", seq)
			projection.Turns = append(projection.Turns, ConversationTurnProjection{
				IdentityID: longChatIdentity, ConversationID: chat, Seq: seq,
				Role: "user", Content: content, ContentHash: conversationContentHash(content),
				OccurredAt: start.Add(time.Duration(minute)*time.Minute + time.Duration(seq)*time.Second),
				SourceRef:  fmt.Sprintf("postgres://%s/turns/%d", chat, seq),
			})
		}
		if err := client.ApplyConversationProjection(ctx, projection); err != nil {
			t.Fatalf("ApplyConversationProjection: %v", err)
		}
	}
	for name, test := range map[string]struct {
		exclude []RecallExclusion
		limit   int
		want    []string
	}{
		"from the main chat": {[]RecallExclusion{active}, 0, []string{
			"conversation-after 25", longChatID + " 8", "conversation-between 25", "conversation-before 25",
		}},
		"as many as asked": {[]RecallExclusion{active}, 2, []string{"conversation-after 25", longChatID + " 8"}},
		"when none of it can be read": {[]RecallExclusion{{ConversationID: longChatID}}, 0, []string{
			"conversation-after 25", "conversation-between 25", "conversation-before 25",
		}},
		"from another chat": {[]RecallExclusion{{ConversationID: "conversation-after"}}, 0, []string{
			fmt.Sprintf("%s %d", longChatID, longChatTurns), "conversation-between 25", "conversation-before 25",
		}},
	} {
		result, err := client.RecallMemory(ctx, RecallRequest{
			IdentityID: longChatIdentity, Mode: RecallModeRecent, Limit: test.limit, Exclude: test.exclude,
		})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got []string
		for _, evidence := range result.Evidence {
			got = append(got, fmt.Sprintf("%s %d", evidence.Conversation.ConversationID, evidence.Conversation.AnchorSeq))
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s = %q, want %q", name, got, test.want)
		}
	}
}
