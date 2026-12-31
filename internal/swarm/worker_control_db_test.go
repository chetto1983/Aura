//go:build db_integration

package swarm

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
)

type controlRuntimeProbe struct {
	started  chan agent.WorkerControlParams
	register func() // what happens just before the worker can be reached
}

func (p *controlRuntimeProbe) StartWorker(_ context.Context, params agent.WorkerControlParams) (agent.WorkerControlSession, error) {
	if p.register != nil {
		p.register()
	}
	p.started <- params
	var once sync.Once
	var err error
	return agent.WorkerControlSession{RunID: "run-" + uuid.NewString(), Finish: func() error { once.Do(func() { err = params.OnClose() }); return err }}, nil
}

type controlBlockingClient struct{ started chan struct{} }

func (c *controlBlockingClient) Stream(ctx context.Context, _ llm.Request) (<-chan llm.Chunk, error) {
	close(c.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

func (r *jobRig) liveWorker(probe *controlRuntimeProbe, model llm.Client) {
	r.loop.Worker = testRunConfig(r.t, model, 25)
	r.loop.Worker.Controls, r.loop.Worker.Steer = probe, r.queue
}

// A worker in the middle of a model call is stopped at once, and its row is neither tried again nor
// written to by the worker that was stopped.
func TestAStoppedWorkerIsInterruptedAndNotRetried(t *testing.T) {
	r := newJobRig(t)
	job := r.sendOut(r.conv, "lungo")
	probe := &controlRuntimeProbe{started: make(chan agent.WorkerControlParams, 1)}
	model := &controlBlockingClient{started: make(chan struct{})}
	r.liveWorker(probe, model)
	ctx, cancel := context.WithCancel(identityctx.WithIdentityID(t.Context(), r.owner))
	defer cancel()
	claimed := r.claim(1)["lungo"]
	done := make(chan error, 1)
	go func() { done <- r.loop.processJob(ctx, claimed); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case <-model.started:
	case err := <-done:
		t.Fatalf("the worker ended before its model was asked: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the model was not asked")
	}
	if stopped := r.stop(job); stopped != 1 {
		t.Fatalf("stopped %d workers", stopped)
	}
	(<-probe.started).Stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the stopped worker ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the worker did not stop promptly")
	}
	if states := r.states(job); !slices.Equal(states, []string{"canceled"}) || len(r.claim(1)) != 0 {
		t.Fatalf("workers %v, want it stopped and not claimed again", states)
	}
}

// The stop lands after the worker was claimed and before it could be reached: the model never runs.
func TestAStopBeforeTheWorkerCanBeReachedStartsNoModel(t *testing.T) {
	r := newJobRig(t)
	job := r.sendOut(r.conv, "lungo")
	probe := &controlRuntimeProbe{started: make(chan agent.WorkerControlParams, 1)}
	probe.register = func() { r.stop(job) }
	model := newRouter().route("lungo", outcome{kind: "fail"})
	r.liveWorker(probe, model)
	if err := r.loop.processJob(t.Context(), r.claim(1)["lungo"]); !errors.Is(err, documents.ErrIngestionJobLeaseLost) {
		t.Fatalf("the worker ended with %v, want its row no longer its own", err)
	}
	if model.calls["lungo"] != 0 {
		t.Fatal("a stopped worker asked the model")
	}
	if states := r.states(job); !slices.Equal(states, []string{"canceled"}) {
		t.Fatalf("workers %v, want it stopped", states)
	}
}
