//go:build db_integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/chetto1983/aura/internal/toolinvocations"
	"github.com/google/uuid"
)

// replSkill is the Destructive skill_manage the gateway asks the operator about.
type replSkill struct {
	mu  sync.Mutex
	ran []string
}

func (*replSkill) Spec() tools.Spec {
	return tools.Spec{
		Name: "skill_manage", Summary: "skill_manage", Description: "skill_manage",
		Parameters: json.RawMessage(`{"type":"object"}`), Mutating: true,
		OperationScope: tools.OperationScopeAgent, OperationNormalizer: tools.OperationNormalizerCanonical,
		ReplayPolicy: tools.ReplayToolResult,
	}
}

func (s *replSkill) Execute(_ context.Context, raw json.RawMessage) (tools.ToolResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ran = append(s.ran, string(raw))
	return tools.ToolResult{Preview: "deleted"}, nil
}

// The REPL answers a parked call's card by one of its options (T12-C4). Approve once is an accept,
// and the loop's next turn is the continuation: it runs the approved call once, under its id, and
// the model answers on its result. On the real stores, since the accept moves the record in the
// resume transaction.
func TestREPLAcceptOfParkedCallDrivesTheContinuation(t *testing.T) {
	pool := mcpAuditMigratedPool(t)
	owner := identityctx.LocalOperatorIdentity
	ctx := identityctx.WithIdentityID(t.Context(), owner)
	if err := conversations.InitEncoder(); err != nil {
		t.Fatal(err)
	}
	conv := conversations.New(pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	thread := uuid.NewString()
	if _, err := conv.Create(ctx, conversations.CreateParams{ID: thread, IdentityID: owner, Model: "test", Metadata: []byte("{}")}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := conv.DeleteForIdentity(identityctx.WithIdentityID(context.Background(), owner), thread, owner); err != nil {
			t.Errorf("clean up conversation: %v", err)
		}
	})
	pauses := askuser.New(pool)
	records := toolapprovals.NewStore(pool)
	committer := runner.NewPoolResumeCommitter(pool, conv, pauses)
	committer.SetToolApprovals(records)
	ledger := toolinvocations.New(pool)
	skill := &replSkill{}
	reg := tools.NewRegistry()
	reg.Register(tools.TextResponse{})
	reg.Register(tools.AskUser{})
	reg.Register(skill)
	const deleteArgs = `{"action":"delete","name":"obsolete-skill"}`
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("G", "skill_manage", deleteArgs)),
		textResponseTurn("F", "Deleted the obsolete skill.", llm.Usage{PromptTokens: 50, CompletionTokens: 10}),
	)
	cfg := &config.Config{LLM: llm.Config{Model: "test", ContextWindow: 1000000, MaxOutputTokens: 32768, TotalTimeoutSec: 120}}
	run := runner.New(runner.Deps{
		Conv: conv, Pause: pauses, ApprovalExpiry: pauses,
		Identity: memIdentityStore{}, CacheMetrics: memCacheMetricStore{}, ToolInvocations: ledger,
		Gateway:         gateway.New(config.ProfileSingleUserHardened, ledger),
		ResumeCommitter: committer, ToolApprovals: records, Paths: conv,
		Client:   agenttest.TitleClient{Main: client, Title: agenttest.NewFakeClient(agenttest.TextChunks("stop", "Skills"))},
		Registry: reg, LLM: cfg.LLM, TitleTimeout: time.Second, StopTimeout: time.Second,
	})
	var out, errOut bytes.Buffer
	d := replDeps{
		in: strings.NewReader("remove the obsolete skill\n1\n"), out: &out, errOut: &errOut,
		run: run, cfg: cfg, convID: thread, newTurnCtx: plainTurnCtx,
	}

	if err := chatLoop(ctx, d); err != nil {
		t.Fatalf("chatLoop: %v (stderr %s)", err, errOut.String())
	}

	// The record stores the arguments as jsonb, which normalizes their spacing and key order.
	var ran, want map[string]any
	if len(skill.ran) != 1 || json.Unmarshal([]byte(skill.ran[0]), &ran) != nil ||
		json.Unmarshal([]byte(deleteArgs), &want) != nil || !reflect.DeepEqual(ran, want) {
		t.Fatalf("runs = %v, want the approved delete once", skill.ran)
	}
	if !strings.Contains(out.String(), "skill_manage") || !strings.Contains(out.String(), "1) Approve once") ||
		!strings.Contains(out.String(), "Deleted the obsolete skill.") {
		t.Fatalf("REPL output lacks the card or the answer:\n%s\nstderr: %s", out.String(), errOut.String())
	}
	if open, err := records.Open(ctx, owner, thread); err != nil || len(open) != 0 {
		t.Fatalf("open records after the continuation = %+v, %v; want none", open, err)
	}
	reqs := client.RecordedRequests()
	if len(reqs) != 2 {
		t.Fatalf("model calls = %d, want the park round and the continuation", len(reqs))
	}
	var answers int
	for _, m := range reqs[1].Messages {
		if m.Role == llm.RoleTool && m.ToolCallID == "G" {
			answers++
		}
	}
	if answers != 1 {
		t.Fatalf("the continuation read %d tool messages for G, want one", answers)
	}
}
