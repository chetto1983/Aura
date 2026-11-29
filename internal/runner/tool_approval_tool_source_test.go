package runner

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

const rmBuildArgs = `{"command":"rm -rf build"}`

// shellBox is a workspace container double: it runs nothing, logs each wrapped command and
// answers with the cwd marker the shell's tracking reads.
type shellBox struct {
	mu  sync.Mutex
	ran []string
}

func (b *shellBox) Resolve(_ context.Context, spec usersandbox.SandboxSpec) (usersandbox.BoxHandle, error) {
	return usersandbox.BoxHandle{ContainerID: "box-" + spec.IdentityID, IdentityID: spec.IdentityID}, nil
}

func (b *shellBox) Exec(_ context.Context, _ usersandbox.BoxHandle, req usersandbox.ExecRequest) (usersandbox.ExecResult, error) {
	if command, wrapped := strings.CutPrefix(req.Command, "{\n"); wrapped {
		command, _, _ = strings.Cut(command, "\n}\n")
		b.mu.Lock()
		b.ran = append(b.ran, req.Dir+": "+command)
		b.mu.Unlock()
	}
	return usersandbox.ExecResult{Stdout: []byte("done\n__AURA_CWD__ /workspace/proj\n")}, nil
}

func (b *shellBox) Suspend(context.Context, usersandbox.BoxHandle) error { return nil }
func (b *shellBox) Resume(context.Context, usersandbox.BoxHandle) error  { return nil }
func (b *shellBox) Stop(context.Context, usersandbox.BoxHandle) error    { return nil }

func (b *shellBox) commands() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.ran...)
}

func boxShell(box *shellBox) *tools.ShellExec {
	return &tools.ShellExec{Router: usersandbox.NewSandboxRouter(box, config.SandboxConfig{
		Image: "aura-sandbox:test", CPULimit: 1, MemoryLimit: 1 << 30, PidsLimit: 128,
	})}
}

// A run with nobody to park for dispatches the destructive command, and the shell refuses it at
// its own Execute. The refusal is a refusal on the ledger, as the gateway's own deny is.
func TestHeadlessShellRefusalIsARefusal(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", `(?i)\brm\s+-rf\b`)
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("R", "shell_exec", rmBuildArgs)),
		agenttest.TextChunks("stop", "I could not run it."),
	)
	r, _, _ := newTestRunner(t, client)
	box := &shellBox{}
	r.registry.Register(boxShell(box))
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
	if got := box.commands(); len(got) != 0 {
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
