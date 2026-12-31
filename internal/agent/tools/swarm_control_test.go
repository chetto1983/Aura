package tools

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/steer"
)

type jobCall struct{ action, owner, conv, job, text string }

type fakeJobController struct {
	calls  []jobCall
	result JobControlResult
	err    error
}

func (f *fakeJobController) StopJob(_ context.Context, owner, conv, job string) (JobControlResult, error) {
	f.calls = append(f.calls, jobCall{"stop", owner, conv, job, ""})
	return f.result, f.err
}

func (f *fakeJobController) CorrectJob(_ context.Context, owner, conv, job, text string) (JobControlResult, error) {
	f.calls = append(f.calls, jobCall{"correct", owner, conv, job, text})
	return f.result, f.err
}

func swarmControlCall(t *testing.T, jobs JobController, args string) (string, error) {
	t.Helper()
	ctx := identityctx.WithIdentityID(WithToolCallContext(t.Context(), "conv-7", "call-1", t.TempDir(), 1<<16), "owner-1")
	result, err := (&SwarmControl{Jobs: jobs}).Execute(ctx, json.RawMessage(args))
	return result.Preview, err
}

func TestSwarmControlActsOnTheJobsOfItsOwnChat(t *testing.T) {
	jobs := &fakeJobController{result: JobControlResult{Outcome: JobCorrected}}
	for _, args := range []string{`{"action":"stop"}`, `{"action":"stop","job":" f-a "}`, `{"action":"correct","job":"f-a","text":"solo \"sotto\" i 400 € 🙂"}`} {
		if _, err := swarmControlCall(t, jobs, args); err != nil {
			t.Fatalf("%s: %v", args, err)
		}
	}
	want := []jobCall{{"stop", "owner-1", "conv-7", "", ""}, {"stop", "owner-1", "conv-7", "f-a", ""}, {"correct", "owner-1", "conv-7", "f-a", `solo "sotto" i 400 € 🙂`}}
	if !slices.Equal(jobs.calls, want) {
		t.Fatalf("calls %+v, want %+v", jobs.calls, want)
	}
}

func TestSwarmControlSaysWhatToTellOfEachOutcome(t *testing.T) {
	for outcome, want := range map[JobOutcome]string{
		"not_found":        "nothing changed. Leave job out",
		"none_running":     "No job of this conversation is running",
		"which_one":        "naming the jobs by title",
		"already_ended":    "already ended by itself",
		"already_stopped":  "closed its question",
		"stopped":          "The job is stopped.",
		"corrected":        "A part at work usually reads it at its next step; should it end first, the answer that brings it says so",
		"too_many_changes": "takes no more changes",
	} {
		got, err := swarmControlCall(t, &fakeJobController{result: JobControlResult{Outcome: outcome, Title: "Prezzi"}}, `{"action":"stop"}`)
		if err != nil || !strings.Contains(got, `"outcome":"`+string(outcome)+`"`) || !strings.Contains(got, `"title":"Prezzi"`) || !strings.Contains(got, want) {
			t.Errorf("%s: %s, %v", outcome, got, err)
		}
	}
	for name, c := range map[string]struct {
		result JobControlResult
		want   []string
	}{
		"parts done":       {JobControlResult{Outcome: JobStopped, PartsDone: 1}, []string{"arrives by itself", "do not give it now", "Do not do its work yourself"}},
		"parts without it": {JobControlResult{Outcome: JobCorrected, PartsWithoutChange: []string{"prezzi di Rossi"}}, []string{`"parts_without_change":["prezzi di Rossi"]`, "do not have the change", "offer to do them again"}},
		"parts that wait":  {JobControlResult{Outcome: JobCorrected, PartsWaiting: 1}, []string{`"parts_waiting":1`, "still waits for the user's answer"}},
		"two running":      {JobControlResult{Outcome: JobAmbiguous, Jobs: []OpenJob{{Job: "f-a", Title: "Prezzi"}, {Job: "f-b", Title: "Voli"}}}, []string{"naming the jobs by title", "Never show a job value", "f-a", "Voli"}},
	} {
		got, err := swarmControlCall(t, &fakeJobController{result: c.result}, `{"action":"stop"}`)
		for _, want := range c.want {
			if err != nil || !strings.Contains(got, want) {
				t.Errorf("%s lacks %q: %s, %v", name, want, got, err)
			}
		}
	}
}

// Whatever fails, the model is told that the job may still run, never that it is stopped.
func TestSwarmControlNeverCallsAFailureDone(t *testing.T) {
	down := &fakeJobController{err: errors.New("no database")}
	for name, c := range map[string]struct {
		jobs       JobController
		args, want string
	}{
		"stop not stored":     {down, `{"action":"stop"}`, "could not be stopped and may still be running"},
		"correction not sent": {down, `{"action":"correct","text":"x"}`, "goes on without it"},
		"too long":            {&fakeJobController{err: steer.ErrTooLarge}, `{"action":"correct","text":"x"}`, "too long"},
		"nothing to correct":  {&fakeJobController{}, `{"action":"correct","text":" \n"}`, "needs text"},
		"unknown action":      {&fakeJobController{}, `{"action":"pause"}`, "unknown action"},
		"not bound":           {nil, `{"action":"stop"}`, "not available"},
		"not an object":       {&fakeJobController{}, `[`, "args"},
	} {
		if got, err := swarmControlCall(t, c.jobs, c.args); err == nil || !strings.Contains(err.Error(), c.want) || got != "" || strings.Contains(err.Error(), "database") {
			t.Errorf("%s: %q, %v; want an error with %q", name, got, err, c.want)
		}
	}
	if _, err := (&SwarmControl{Jobs: down}).Execute(t.Context(), json.RawMessage(`{"action":"stop"}`)); err == nil {
		t.Error("a call outside a person's chat was taken")
	}
}
