//go:build db_integration

package cron

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The run of a task that moves to the main chat says that its result is there: the chat it was asked for
// in is gone, was never named, or is left with a task cancelled while the run went. It says so once the
// task is gone. The runs before it keep their own.
func TestARunNamesTheConversationItAnsweredIn(t *testing.T) {
	s, home := New(migratedPool(t)), uuid.NewString()
	for name, c := range map[string]struct {
		before func(t *testing.T, task string)
		origin string
	}{
		"the chat it was asked for in is gone": {origin: uuid.NewString()},
		"it never had one":                     {},
		"cancelled while it ran": {origin: uuid.NewString(), before: func(t *testing.T, task string) {
			if err := s.CancelTask(t.Context(), task); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			owner := uuid.NewString()
			spec, _ := ParseSchedule("every", "", 5, time.Time{}, "Europe/Rome")
			task, err := s.CreateTask(t.Context(), CreateTaskParams{
				Kind: KindAgentJob, Spec: spec, Payload: []byte(`{"goal":"x"}`), NextRunAt: time.Now().Add(time.Hour),
				NotifyRoute: string(RouteStdout), IdentityID: owner, OriginConversationID: c.origin,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { cleanupTask(t, s.pool, task.ID) })
			earlier := endedRun(t, s, t.Context(), task.ID, "completed", time.Hour)
			run, err := s.InsertRun(t.Context(), task.ID, 0)
			if err != nil {
				t.Fatal(err)
			}
			if c.before != nil {
				c.before(t, task.ID)
			}
			recorder := &fakeConversationRecorder{}
			d, _ := newDispatchFor(t, &fakeHandler{summary: "done"}, KindAgentJob, DispatchDeps{
				Store: s, ConversationRecorder: recorder, TaskConversations: &mainChat{home: home},
			})
			if err := d.Dispatch(t.Context(), task, &Claim{RunID: run.ID}); err != nil {
				t.Fatal(err)
			}
			want := home
			if c.before != nil {
				want = c.origin // A cancelled task keeps its own.
			}
			if moved, err := s.GetTask(t.Context(), task.ID); err != nil || moved.OriginConversationID != want {
				t.Errorf("the task is in %q, %v; want %q", moved.OriginConversationID, err, want)
			}
			if _, err := s.pool.Exec(t.Context(), `DELETE FROM aura.scheduler_tasks WHERE id = $1`, task.ID); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_, _ = s.pool.Exec(context.Background(), `SELECT aura.prune_ended_runs($1, 'infinity')`, owner)
			})
			if len(recorder.appended) != 1 || recorder.appended[0].conversationID != home {
				t.Fatalf("recorded %+v, want one result in the main chat", recorder.appended)
			}
			got, err := s.GetIdentityRun(t.Context(), owner, run.ID)
			if err != nil || got.OriginConversationID != home || got.Status != "completed" || got.TaskKind != KindAgentJob {
				t.Errorf("the run reads %+v, %v; want it in %s", got, err, home)
			}
			if got, err := s.GetIdentityRun(t.Context(), owner, earlier); err != nil || got.OriginConversationID != c.origin {
				t.Errorf("the run before it moved to %q, %v; want %q", got.OriginConversationID, err, c.origin)
			}
			for who, id := range map[string]string{"another person": uuid.NewString(), "nobody": ""} {
				if got, err := s.GetIdentityRun(t.Context(), id, run.ID); !errors.Is(err, ErrTaskNotFound) || got.OriginConversationID != "" {
					t.Errorf("%s reads the run: %+v, %v", who, got, err)
				}
			}
		})
	}
	if _, err := s.GetIdentityRun(t.Context(), uuid.NewString(), uuid.NewString()); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("a run that is gone reads %v", err)
	}
}

// mainChat is a person whose main chat has a real id.
type mainChat struct {
	fakeTaskConversations
	home string
}

func (m *mainChat) MainConversation(context.Context, string) (string, error) { return m.home, nil }
