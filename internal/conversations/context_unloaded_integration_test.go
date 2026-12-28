//go:build db_integration

package conversations

import (
	"testing"

	"github.com/chetto1983/aura/internal/activesources"
	"github.com/chetto1983/aura/internal/llm"
)

// wantUnloaded wants the turns a run on the path that ends at leaf has lost and may look up.
func (c clearedChat) wantUnloaded(step string, leaf int, want activesources.Readable) {
	c.t.Helper()
	got := activesources.Readable{After: 77, Before: 99}
	cfg := roomy
	cfg.AlwaysBlock, cfg.Unloaded = "le skill e il profilo", &got
	if _, err := c.s.LoadManagedHistory(c.ctx, c.id, leaf, cfg); err != nil {
		c.t.Fatalf("%s: %v", step, err)
	}
	if got != want {
		c.t.Errorf("%s: lost %+v, want %+v", step, got, want)
	}
}

func TestALoadedChatSaysWhichOfItsTurnsAreOutOfSight(t *testing.T) {
	c := newClearedChat(t)
	c.append(AppendTurnParams{Seq: 1, Role: llm.RoleSystem, Content: "you are aura"})
	c.say(llm.RoleUser, "prima")
	c.say(llm.RoleAssistant, "va bene")
	c.wantUnloaded("a short chat", 0, activesources.Readable{Before: 2})

	summarise := func(through int) {
		t.Helper()
		if err := c.s.SaveCompaction(c.ctx, c.id, "", Compaction{Summary: "riassunto", CoversThroughSeq: through}); err != nil {
			t.Fatal(err)
		}
	}
	c.say(llm.RoleUser, "seconda")
	summarise(3)
	c.wantUnloaded("after a summary", 0, activesources.Readable{Before: 4})

	c.clear()
	c.say(llm.RoleUser, "terza")
	c.say(llm.RoleAssistant, "certo")
	c.say(llm.RoleUser, "quarta")
	c.wantUnloaded("after a clear", 0, activesources.Readable{After: 4, Before: 5})
	if got := (activesources.Readable{After: 4, Before: 5}); !got.Empty() {
		t.Fatal("a chat just cleared has something to look up")
	}
	summarise(6)
	c.wantUnloaded("after a clear and a summary", 0, activesources.Readable{After: 4, Before: 7})

	// A number is the chat's, whatever the branch: beside this one, 5 to 7 are out of sight.
	other := c.fork(5, llm.RoleUser, "un'altra domanda")
	c.wantUnloaded("on another branch", other, activesources.Readable{After: 4, Before: other})
}
