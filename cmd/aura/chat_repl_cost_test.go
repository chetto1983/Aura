package main

import (
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/conversations"
)

// `aura chat list` shows a total that leaves unpriced turns out as partial or unknown, never
// as the priced sum alone.
func TestConversationListSaysWhatTheTotalLeavesOut(t *testing.T) {
	out := captureStdout(t, func() {
		printConversationList([]conversations.Conversation{
			{ID: "c-1", Status: "active", TotalCostUSD: 0.0123, UnpricedTurns: 2},
			{ID: "c-2", Status: "active", UnpricedTurns: 3},
		})
	})
	for _, want := range []string{"≥ $0.0123 (2 unpriced turns)", "n/a (3 unpriced turns)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("chat list lacks %q:\n%s", want, out)
		}
	}
}
