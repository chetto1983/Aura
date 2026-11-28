package conversations

import (
	"encoding/json"

	"github.com/chetto1983/aura/internal/llm"
)

// repairManagedToolMessagePairs is the model context's repair over a message fixture: each
// message becomes the turn of its position, and the turns go through repairManagedTurns and
// toMessages as LoadManagedHistory's do. The repair used to take messages; the tests written
// against that shape keep reading it through this adapter.
func repairManagedToolMessagePairs(in []llm.Message) []llm.Message {
	turns := make([]Turn, len(in))
	for i, m := range in {
		turns[i] = Turn{Seq: i + 1, ParentSeq: i, Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID}
		if len(m.ToolCalls) > 0 {
			raw, err := json.Marshal(m.ToolCalls)
			if err != nil {
				panic(err)
			}
			turns[i].ToolCalls = raw
		}
	}
	repaired := repairManagedTurns(turns, nil)
	if repaired == nil {
		return nil
	}
	return toMessages(repaired)
}
