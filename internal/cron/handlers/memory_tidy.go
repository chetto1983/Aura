package handlers

import (
	"context"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/tools"
)

// KindMemoryTidy is a person's weekly memory tidy, which only the cockpit's switch creates
// (docs/superpowers/specs/2026-12-12-memory-tidy-system-job-design.md). Its literal MUST equal
// cron.KindMemoryTidy.
const KindMemoryTidy TaskKind = "memory_tidy"

const memoryTidyGoal = "Tidy my memory: load the memory-tidy-aura skill first and follow it. This is the weekly run."

// MemoryTidyHandler runs the tidy as an agent_job with a fixed goal, as the task's owner. Its
// consent is the task's, which is empty, so the gateway refuses a forget.
type MemoryTidyHandler struct {
	Job AgentJobHandler
}

// Meta is an agent_job's, the catch-up of a run the machine was off for included.
func (h MemoryTidyHandler) Meta() HandlerMeta {
	meta := h.Job.Meta()
	meta.Kind = KindMemoryTidy
	return meta
}

// Run tells the report to the record alone: it holds the person's facts, and a notice on stdout
// goes to the process log.
func (h MemoryTidyHandler) Run(ctx context.Context, job Job) (string, error) {
	outcome, err := h.Job.runGoal(ctx, job, memoryTidyGoal, nil)
	job.Tell("", outcome.summary)
	return outcome.summary, err
}

// memoryWrites are the calls of a run that may have changed the person's memory, by call id. A
// call counts from its start: one cut off by the run's deadline never ends, and one that ended in
// an error may have written before it did. Only a call that was refused or held never ran.
type memoryWrites map[string]struct{}

func (w memoryWrites) observe(registry *tools.Registry, inv *agent.ToolInvocation) {
	if inv == nil || registry == nil {
		return
	}
	tool, ok := registry.Get(inv.ToolName)
	if !ok || tool.Spec().MCPServer != "memory" || !tool.Spec().Mutating {
		return
	}
	if inv.Refused || inv.Held {
		delete(w, inv.ToolCallID)
		return
	}
	w[inv.ToolCallID] = struct{}{}
}
