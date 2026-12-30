package swarm

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"go.uber.org/goleak"
)

// slowPage is a page that takes its time to open, or never does (takes 0).
type slowPage struct {
	takes time.Duration
	read  *bool
}

func (slowPage) Spec() tools.Spec {
	return tools.Spec{Name: "slow_page", Summary: "open", Description: "open", Parameters: json.RawMessage(`{"type":"object"}`)}
}

func (p slowPage) Execute(ctx context.Context, _ json.RawMessage) (tools.ToolResult, error) {
	var opened <-chan time.Time
	if p.takes > 0 {
		opened = time.After(p.takes)
	}
	select {
	case <-opened:
		*p.read = true
		return tools.NewResult(ctx, "a page")
	case <-ctx.Done():
		return tools.ToolResult{}, ctx.Err()
	}
}

func runWithSlowPage(t *testing.T, takes time.Duration, wallSec int) (report ChildReport, read bool) {
	t.Helper()
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("c1", "slow_page", `{}`)),
		agenttest.TextChunks("stop", "the report"),
	)
	rc := testRunConfig(t, client, 25)
	steps := 25
	budget, err := agent.NewBudget(agent.BudgetOptions{MaxSteps: &steps, MaxWallclockSec: &wallSec})
	if err != nil {
		t.Fatal(err)
	}
	rc.ParentBudget = budget
	rc.ParentRegistry.Register(slowPage{takes: takes, read: &read})
	rc.Cfg.SwarmChildIdleSec = 1
	out, err := Run(context.Background(), rc, []string{"compare"})
	if err != nil {
		t.Fatal(err)
	}
	return parseReports(t, out)[0], read
}

// TestASlowToolIsNotSilence: on the lab VM (2026-12-30) a worker opening three slow pages was ended for
// two minutes without a word, and all it had read was lost.
func TestASlowToolIsNotSilence(t *testing.T) {
	defer goleak.VerifyNone(t)
	report, read := runWithSlowPage(t, 1500*time.Millisecond, 60)
	if !read || report.Status != StatusOK || report.Summary != "the report" {
		t.Fatalf("page read: %v, report = %+v, want it read and the report", read, report)
	}
}

// TestAToolThatNeverEndsEndsWithTheWorkersTime: no silence is counted while a tool runs, so the worker's
// own time limit must end it.
func TestAToolThatNeverEndsEndsWithTheWorkersTime(t *testing.T) {
	defer goleak.VerifyNone(t)
	started := time.Now()
	report, _ := runWithSlowPage(t, 0, 2)
	if took := time.Since(started); took > 20*time.Second {
		t.Fatalf("the worker ended after %s", took)
	}
	if report.Status == "" || report.Status == StatusRunning {
		t.Fatalf("report = %+v, want a worker that ended", report)
	}
}
