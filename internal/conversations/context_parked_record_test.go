package conversations

import (
	"context"
	"strings"
	"testing"
)

// An open parked turn and the record after it follow the last user turn: they are in the active
// round, which no rung of the ladder condenses or drops, and each rung ends in the same repair.
func TestLadderKeepsARecordAfterAnOpenParkedTurn(t *testing.T) {
	t.Parallel()
	enc, err := encoder()
	if err != nil {
		t.Fatal(err)
	}
	old := strings.TrimSpace(strings.Repeat("an old and long story ", 400))
	turns := []Turn{
		userTurn(1, old), assistantTurn(2, old), userTurn(3, "tidy up"),
		assistantCallsTurn(t, 4, openCall("A", "read_notes"), openCall("B", "skill_manage")),
		toolTurn(5, "A", "a"), assistantTurn(6, "note"),
	}
	for name, tc := range map[string]struct {
		cfg    ContextConfig
		before string
	}{
		"L1 alone":     {ContextConfig{ContextWindow: 128_000, ToolEvictAfterTurns: 1}, old + " " + old},
		"L2.4 summary": {ContextConfig{ContextWindow: 4_000, Summarizer: &fakeSummarizer{summary: "in short"}}, compactionHeader + "in short" + compactionFooter},
		"L2.5 drop":    {ContextConfig{ContextWindow: 4_000}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tc.cfg.OpenToolCalls = map[OpenCall]struct{}{{AssistantSeq: 4, ToolCallID: "B"}: {}}
			tc.cfg.TransientContext = &TransientContext{Content: "memory", BeforeParkedTurn: true}
			got, err := applyContextLadder(context.Background(), "conv", turns, tc.cfg, enc, &fakeRotEmitter{})
			if err != nil {
				t.Fatal(err)
			}
			if want := strings.TrimPrefix(tc.before+" tidy up note memory calls A=a", " "); inOneLine(got) != want {
				t.Fatalf("messages = %q, want %q", inOneLine(got), want)
			}
		})
	}
}
