package tools

import (
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/display"
	"github.com/chetto1983/aura/internal/scoring"
)

// The card is read from the stored call, so what the tool answers is what the display knows.
func TestTheSchedulersAnswerIsReadAsACard(t *testing.T) {
	t.Parallel()
	id := "01a2b809-0ae9-70f3-a2ca-7c2534206164"
	for _, spec := range []resolvedSpec{
		{ScheduleKind: "at", RunAt: time.Date(2030, 1, 1, 9, 30, 0, 0, time.UTC)},
		{ScheduleKind: "every", EveryMinutes: 15},
		{ScheduleKind: "cron", CronExpr: "30 9 * * 1-5", TZ: "Europe/Rome"},
	} {
		for _, kind := range []string{"reminder", "agent_job", "backup_postgres"} {
			res := scheduledResult(id, kind, spec, scoring.ComputeTaskTier(scoring.TaskArgs{Kind: kind}), time.Time{}, "a note on delivery")
			p, ok := display.NormalizeToolPreview(display.PreviewInput{
				ToolCallID: "c1", ToolName: "task", Arguments: `{"action":"schedule"}`, ResultPreview: res.Preview,
			}, display.NewRegistry())
			if !ok || p.ScheduledTask == nil || p.ScheduledTask.TaskID != id || p.ScheduledTask.Kind != kind {
				t.Errorf("%s %s: no card from %q", kind, spec.ScheduleKind, res.Preview)
			}
		}
	}
}
