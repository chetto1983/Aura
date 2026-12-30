//go:build db_integration

package conversations

import (
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
)

func TestARecordIsAnsweredByAurasOwnLastWordAlone(t *testing.T) {
	const key = "f-0123456789abcdef"
	calls := []byte(`[{"id":"c1","type":"function","function":{"name":"x","arguments":"{}"}}]`)
	turn := func(p AppendTurnParams) AppendTurnParams {
		if p.Role == "" {
			p.Role = llm.RoleAssistant
		}
		if p.Content == "" {
			p.Content = "x"
		}
		return p
	}
	for name, c := range map[string]struct {
		after []AppendTurnParams
		want  bool
	}{
		"nothing after it":          {nil, false},
		"her answer":                {[]AppendTurnParams{{}}, true},
		"her answer after a call":   {[]AppendTurnParams{{ToolCalls: calls}, {Role: llm.RoleTool, ToolCallID: "c1"}, {}}, true},
		"a call alone":              {[]AppendTurnParams{{ToolCalls: calls}, {Role: llm.RoleTool, ToolCallID: "c1"}}, false},
		"a broken answer":           {[]AppendTurnParams{{Interrupted: InterruptedTimeout}}, false},
		"another record":            {[]AppendTurnParams{{DeliveryKey: "run:1"}}, false},
		"another job's words":       {[]AppendTurnParams{{DeliveryKey: "f-aaaaaaaaaaaaaaaa:said"}}, false},
		"the answer to another job": {[]AppendTurnParams{{DeliveryKey: "f-aaaaaaaaaaaaaaaa"}, {}}, false},
		"its own words":             {[]AppendTurnParams{{DeliveryKey: key + ":said"}}, true},
		"the answer to a message":   {[]AppendTurnParams{{Role: llm.RoleUser}, {}}, false},
		"her answer, then a talk":   {[]AppendTurnParams{{}, {Role: llm.RoleUser}, {}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			tr := newTree(t)
			tr.add(llm.RoleUser, "compare", "", -1)
			tr.add(llm.RoleAssistant, "I sent it out", "", -1)
			if got, err := tr.s.RecordIsAnswered(ownerCtx(), tr.convID, key); err != nil || got {
				t.Fatalf("without a record: %v, %v", got, err)
			}
			tr.add(llm.RoleAssistant, "the report", key, -1)
			for _, p := range c.after {
				p = turn(p)
				p.ConversationID = tr.convID
				if err := tr.s.AppendTurn(ownerCtx(), p); err != nil {
					t.Fatal(err)
				}
			}
			if got, err := tr.s.RecordIsAnswered(ownerCtx(), tr.convID, key); err != nil || got != c.want {
				t.Fatalf("answered = %v, %v, want %v", got, err, c.want)
			}
			stranger := identityctx.WithIdentityID(t.Context(), "00000000-0000-4000-8000-0000000000ff")
			if got, err := tr.s.RecordIsAnswered(stranger, tr.convID, key); err != nil || got {
				t.Fatalf("another person reads %v, %v", got, err)
			}
		})
	}
	if _, err := newTree(t).s.RecordIsAnswered(ownerCtx(), "not a uuid", key); err == nil {
		t.Fatal("a malformed conversation was read")
	}
}
