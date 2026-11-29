package runner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/agenttest/shellbox"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

const rmBuildArgs = `{"command":"rm -rf build"}`

// A run with nobody to park for dispatches the destructive command, and the shell refuses it at
// its own Execute. The refusal is a refusal on the ledger, as the gateway's own deny is.
func TestHeadlessShellRefusalIsARefusal(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", `(?i)\brm\s+-rf\b`)
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("R", "shell_exec", rmBuildArgs)),
		agenttest.TextChunks("stop", "I could not run it."),
	)
	r, _, _ := newTestRunner(t, client)
	box := &shellbox.Box{}
	r.registry.Register(box.Shell())
	ledger := newFakeToolInvocationStore()
	r.toolInvocations = ledger
	convID := newConvID(t)
	mustCreate(t, r, convID)

	ctx := identityctx.WithIdentityID(context.Background(), "00000000-0000-0000-0000-000000000001")
	if _, err := drain(r.Turn(ctx, convID, new("clean the build"))); err != nil {
		t.Fatalf("turn: %v", err)
	}
	var end *toolinvocations.Event
	for i, e := range ledger.events {
		if e.ToolCallID == "R" && e.Event == toolinvocations.EventEnd {
			end = &ledger.events[i]
		}
	}
	if end == nil || end.Meta["gateway_verdict"] != "deny" || end.Status != "error" ||
		!strings.Contains(end.Error, "needs the operator's approval and the operator is not in this run") {
		t.Fatalf("R's end row = %+v, want the refusal with gateway_verdict=deny", end)
	}
	if got := box.Commands(); len(got) != 0 {
		t.Fatalf("the box ran %v", got)
	}
}

// P17, Minor-7: the record holds the review's binding and ran note, cut to the 4096 characters
// migration 0160 allows so a long path never rolls the park round back, and the accept carries
// both back to the tool.
func TestParkedRecordCarriesTheBindingAndTheRanNote(t *testing.T) {
	long := strings.Repeat("è", 5000)
	pause := askuser.InsertParams{ConversationID: "conv-1", Token: "tok-1", ToolCallID: "R"}
	rec := parkedCallRecord("owner-1", pause, &agent.ParkedApproval{
		Source: string(toolapprovals.SourceTool), ToolName: "shell_exec", ExecuteArgs: json.RawMessage(rmBuildArgs),
		Binding: "tracked-cwd:/workspace/" + long, RanNote: "in /workspace/" + long,
	})
	if utf8.RuneCountInString(rec.Binding) != 4096 || !strings.HasPrefix(rec.Binding, "tracked-cwd:/workspace/è") ||
		utf8.RuneCountInString(rec.RanNote) != 4096 || !utf8.ValidString(rec.RanNote) {
		t.Fatalf("binding %d runes, ran note %d runes; want both cut to 4096", utf8.RuneCountInString(rec.Binding), utf8.RuneCountInString(rec.RanNote))
	}

	plan := parkedTurnPlan{run: []toolapprovals.Record{{
		ConversationID: "conv-1", ToolCallID: "R", ToolName: "shell_exec", Binding: "tracked-cwd:/workspace/proj", RanNote: "in /workspace/proj",
	}}}
	if calls := plan.approvedCalls(); calls[0].Binding != "tracked-cwd:/workspace/proj" || calls[0].RanNote != "in /workspace/proj" {
		t.Fatalf("approved call = %+v, want the record's binding and ran note", calls[0])
	}
}
