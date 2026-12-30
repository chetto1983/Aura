package conversations

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/activesources"
	"github.com/chetto1983/aura/internal/llm"
)

// Whichever way the ladder shortens a chat, it says where the first of its turns still in the prompt
// stands: never the number of the always-block, of a summary or of the pointer.
func TestTheLadderSaysWhereThePromptBegins(t *testing.T) {
	long := overBudgetTurns()
	short := []Turn{long[0], {Seq: 2, Role: llm.RoleUser, Content: "q"}, {Seq: 3, Role: llm.RoleAssistant, Content: "a"}, long[3], long[4]}
	stored := &fakeCompactionCache{present: true, stored: Compaction{Summary: "condensed", CoversThroughSeq: 3, SourceTurns: 2}}
	roomyWindow := ContextConfig{ContextWindow: 200_000, MaxOutputTokens: 1000, ToolEvictAfterTurns: 100}
	small := overBudgetConfig()
	early := ContextConfig{ContextWindow: 40_000, MaxOutputTokens: 1, ToolEvictAfterTurns: 100, CompactionTriggerPercent: 1}

	for name, test := range map[string]struct {
		turns []Turn
		cfg   ContextConfig
		sum   Summarizer
		cache compactionCache
		want  int
		// dropped: no summary stands for the turns before, and a line says where they are.
		dropped bool
	}{
		"all of it is there":       {turns: short, cfg: roomyWindow, want: 2},
		"a stored summary":         {turns: short, cfg: roomyWindow, sum: &fakeSummarizer{}, cache: stored, want: 4},
		"a summary made early":     {turns: long, cfg: early, sum: &fakeSummarizer{summary: "condensed"}, want: 4},
		"a summary at the cap":     {turns: long, cfg: small, sum: &fakeSummarizer{summary: "condensed"}, want: 4},
		"turns dropped":            {turns: long, cfg: small, want: 4, dropped: true},
		"a summary that failed":    {turns: long, cfg: small, sum: &fakeSummarizer{err: errors.New("down")}, want: 4, dropped: true},
		"no turn beside a summary": {turns: []Turn{long[0], compactionTurn("condensed", 3)}, cfg: roomyWindow, want: 0},
		"no turn at all":           {cfg: roomyWindow, want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			var unloaded activesources.Readable
			cfg := test.cfg
			cfg.AlwaysBlock, cfg.ProjectedThroughSeq = "the skills", 3
			cfg.Summarizer, cfg.compactionCache, cfg.Unloaded = test.sum, test.cache, &unloaded
			msgs, err := applyContextLadder(context.Background(), "conv", test.turns, cfg, mustEncoderRaw(t), &fakeRotEmitter{})
			if err != nil {
				t.Fatal(err)
			}
			if unloaded.Before != test.want {
				t.Fatalf("the prompt begins at turn %d, want %d", unloaded.Before, test.want)
			}
			// What the pointer sends the model to read is exactly what the recall may read.
			if got := strings.Contains(joinContent(msgs), "[Turns 2-3 of this conversation"); got != test.dropped {
				t.Fatalf("the prompt points at turns 2 to 3: %v, want %v: %.200q", got, test.dropped, joinContent(msgs))
			}
			if test.dropped && (!unloaded.Has(2) || !unloaded.Has(3) || unloaded.Has(4)) {
				t.Fatalf("the pointer names turns outside %+v", unloaded)
			}
		})
	}
}
