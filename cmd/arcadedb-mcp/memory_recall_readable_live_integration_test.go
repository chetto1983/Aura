//go:build arcadedb_integration

package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/activesources"
	"github.com/chetto1983/aura/internal/arcadedb"
)

type agentMemoryLiveReadableHeaderKey struct{}

// The call the line in a shortened prompt names (internal/conversations/context_offload.go), made from
// the chat it is about: "open" at the first dropped turn, then "scroll" with the cursor.
func TestAgentMemoryMCPLive_LongChatFromInside(t *testing.T) {
	verifyAgentMemoryLiveNoLeaks(t)
	const chat = "conversation-long"
	sessions, identities, _, _ := newAgentMemoryLiveMCPWithOptions(t, 1, "", agentMemoryLiveMCPOptions{
		strictDependencies: true,
		headerFunc: func(ctx context.Context) map[string]string {
			headers := agentMemoryLiveRecallHeaders(ctx)
			if stretch, ok := ctx.Value(agentMemoryLiveReadableHeaderKey{}).(string); ok {
				headers[activesources.ReadableHeader] = stretch
			}
			return headers
		},
	})
	identity := identities[0]
	ctx, cancel := context.WithTimeout(t.Context(), agentMemoryLiveTimeout)
	defer cancel()
	words := map[int]string{2: "the saffron is cleared", 5: "the cardamom was agreed", 9: "the turmeric is in the prompt"}
	projection := arcadedb.ConversationProjection{IdentityID: identity, ConversationID: chat}
	for seq := 1; seq <= 10; seq++ {
		content := words[seq]
		if content == "" {
			content = fmt.Sprintf("message %d", seq)
		}
		projection.Turns = append(projection.Turns, arcadedb.ConversationTurnProjection{
			IdentityID: identity, ConversationID: chat, Seq: seq, Role: "user", Content: content,
			ContentHash: recallLiveContentHash(content), OccurredAt: time.Now().UTC().Add(time.Duration(seq-20) * time.Minute),
			SourceRef: fmt.Sprintf("postgres://long/turn/%d", seq),
		})
	}
	if err := agentMemoryLiveTenantClient(t, ctx, identity).ApplyConversationProjection(ctx, projection); err != nil {
		t.Fatalf("ApplyConversationProjection: %v", err)
	}
	header, err := activesources.Encode([]activesources.Source{{ConversationID: chat, TurnID: agentMemoryLiveParentRunID}})
	if err != nil {
		t.Fatal(err)
	}
	olderAura := context.WithValue(ctx, agentMemoryLiveRecallHeaderKey{}, header)
	aura := context.WithValue(olderAura, agentMemoryLiveReadableHeaderKey{},
		activesources.EncodeReadable(activesources.Readable{After: 3, Before: 8}))
	recall := func(ctx context.Context, arguments map[string]any) (MemoryRecallOutput, []int, string) {
		t.Helper()
		output := callAgentMemoryLiveJSON[MemoryRecallOutput](t, ctx, sessions[identity], "memory_recall", arguments)
		var seqs []int
		var text strings.Builder
		for _, evidence := range output.Evidence {
			for _, turn := range evidence.Conversation.Turns {
				seqs = append(seqs, turn.Seq)
				text.WriteString(turn.Content + "\n")
			}
		}
		return output, seqs, text.String()
	}
	open := map[string]any{"mode": "open", "conversation_id": chat, "anchor_seq": 4, "limit": 3}

	page, seqs, _ := recall(aura, open)
	if !slices.Equal(seqs, []int{4, 5, 6}) || page.NextCursor == "" {
		t.Fatalf("open = %v, %+v", seqs, page)
	}
	page, seqs, _ = recall(aura, map[string]any{"mode": "scroll", "cursor": page.NextCursor})
	if !slices.Equal(seqs, []int{7}) || page.NextCursor != "" {
		t.Fatalf("scroll = %v, %+v; want turn 7 and the end", seqs, page)
	}
	if _, _, text := recall(aura, map[string]any{"query": "cardamom"}); !strings.Contains(text, words[5]) {
		t.Fatalf("the word said before the summary is not found: %q", text)
	}
	for _, query := range []string{"saffron", "turmeric"} {
		if _, seqs, text := recall(aura, map[string]any{"query": query}); strings.Contains(text, query) {
			t.Fatalf("%q came back from turns %v", query, seqs)
		}
	}

	if page, seqs, _ := recall(olderAura, open); len(seqs) != 0 || page.Reason != "active_conversation_excluded" {
		t.Fatalf("with an Aura that sends no stretch = %v, %+v; want the chat left out", seqs, page)
	}
}
