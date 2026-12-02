package main

import (
	"context"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
)

// runProbe records the scheduled-run mark a handler's context carries.
type runProbe struct {
	kind   handlers.TaskKind
	marked string
}

func (p *runProbe) Meta() handlers.HandlerMeta { return handlers.HandlerMeta{Kind: p.kind} }

func (p *runProbe) Run(ctx context.Context, _ handlers.Job) (string, error) {
	p.marked = tools.ScheduledRunID(ctx)
	return "", nil
}

// Every kind's run is marked with its run id where it is dispatched, so the ledger rows a
// message's send writes into its conversation never count as a chat trial's evidence, as an
// agent_job's do not (spec 2026-12-01, "Only chat rows count").
func TestEveryDispatchedRunIsMarkedWithItsRun(t *testing.T) {
	t.Parallel()
	for _, kind := range []handlers.TaskKind{handlers.KindAgentJob, handlers.KindMessage, handlers.KindReminder} {
		probe := &runProbe{kind: kind}
		if _, err := (handlerAdapter{inner: probe}).Run(context.Background(), cron.Job{RunID: "run-" + string(kind)}); err != nil {
			t.Fatal(err)
		}
		if probe.marked != "run-"+string(kind) {
			t.Errorf("%s run marked %q, want its run id", kind, probe.marked)
		}
	}
}

// A scheduled agent_job reads its consent from the scheduler store: with no consent source wired,
// no run would run.
func TestCronAgentJobsReadTheirConsent(t *testing.T) {
	t.Parallel()
	deps := newCronAgentDeps(&chatEnv{cfg: &config.Config{}}, cron.New(nil))
	if _, ok := deps.Consents.(cronConsents); !ok {
		t.Fatalf("Consents = %#v, want the scheduler store", deps.Consents)
	}
}
