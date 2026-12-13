package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/pimwatch"
)

const tidyOwner = "22222222-2222-2222-2222-222222222222"

// fakeTidyTasks keeps one person's tidy tasks, as the scheduler's store would.
type fakeTidyTasks struct {
	tasks   []cron.Task
	runs    []cron.Run
	created []cron.CreateTaskParams
	// lost is the task another click created between this one's read and its insert.
	lost *cron.Task
	err  error
}

func (f *fakeTidyTasks) ListLiveTasksOfKind(_ context.Context, identityID string, kind cron.TaskKind) ([]cron.Task, error) {
	if identityID != tidyOwner || kind != cron.KindMemoryTidy {
		return nil, fmt.Errorf("asked for %s of %s", kind, identityID)
	}
	return f.tasks, f.err
}

func (f *fakeTidyTasks) CreateTask(_ context.Context, p cron.CreateTaskParams) (cron.Task, error) {
	if f.lost != nil {
		f.tasks = append(f.tasks, *f.lost)
		return cron.Task{}, fmt.Errorf("create: %w", &pgconn.PgError{Code: "23505"})
	}
	f.created = append(f.created, p)
	task := cron.Task{ID: "t1", Kind: p.Kind, Status: "active", TZ: p.Spec.TZ, NextRunAt: p.NextRunAt}
	f.tasks = append(f.tasks, task)
	return task, nil
}

func (f *fakeTidyTasks) setStatus(id, from, to string) error {
	for i := range f.tasks {
		if f.tasks[i].ID == id && f.tasks[i].Status == from {
			f.tasks[i].Status = to
			return nil
		}
	}
	return fmt.Errorf("%s: %w", id, cron.ErrTaskNotFound)
}

func (f *fakeTidyTasks) PauseTask(_ context.Context, id string) error {
	return f.setStatus(id, "active", "paused")
}

func (f *fakeTidyTasks) ResumeTask(_ context.Context, id string, now time.Time) (time.Time, error) {
	return now, f.setStatus(id, "paused", "active")
}

func (f *fakeTidyTasks) ListRunsForTask(_ context.Context, _ string, limit, _ int) ([]cron.Run, error) {
	return f.runs[:min(limit, len(f.runs))], nil
}

type tidyLocale struct {
	lang pimwatch.Lang
	zone string
}

func (l tidyLocale) Language(context.Context, string) pimwatch.Lang { return l.lang }

func (l tidyLocale) Location(context.Context, string) *time.Location {
	loc, err := time.LoadLocation(l.zone)
	if err != nil {
		panic(err)
	}
	return loc
}

func tidySwitch(tasks *fakeTidyTasks) *memoryTidy {
	return &memoryTidy{tasks: tasks, locale: tidyLocale{lang: pimwatch.LangIT, zone: "Europe/Rome"}}
}

func TestTheMemoryTidyStartsOff(t *testing.T) {
	tasks := &fakeTidyTasks{}
	status, err := tidySwitch(tasks).Status(context.Background(), tidyOwner)
	if err != nil || status.Enabled || status.NextRunAt != nil || status.LastRunFailed || len(tasks.created) != 0 {
		t.Fatalf("status = %+v, %v, created %d", status, err, len(tasks.created))
	}
}

func TestTurningTheTidyOnSchedulesSundayAtThreeInThePersonsZone(t *testing.T) {
	for lang, text := range map[pimwatch.Lang]string{pimwatch.LangIT: "Riordino della memoria", pimwatch.LangEN: "Memory tidy"} {
		tasks := &fakeTidyTasks{}
		tidy := tidySwitch(tasks)
		tidy.locale = tidyLocale{lang: lang, zone: "Europe/Rome"}
		status, err := tidy.SetEnabled(context.Background(), tidyOwner, true)
		if err != nil || !status.Enabled || status.NextRunAt == nil || status.TZ != "Europe/Rome" {
			t.Fatalf("status = %+v, %v", status, err)
		}
		next := status.NextRunAt.In(tidy.locale.Location(context.Background(), tidyOwner))
		if next.Weekday() != time.Sunday || next.Hour() != 3 || next.Minute() != 0 {
			t.Errorf("next run = %v, want Sunday at 03:00", next)
		}
		if len(tasks.created) != 1 {
			t.Fatalf("created %d tasks, want 1", len(tasks.created))
		}
		got := tasks.created[0]
		if got.Kind != cron.KindMemoryTidy || got.IdentityID != tidyOwner || got.NotifyRoute != "stdout" || got.Spec.CronExpr != "0 3 * * 0" {
			t.Errorf("created %+v", got)
		}
		if want := `{"text":"` + text + `"}`; string(got.Payload) != want {
			t.Errorf("payload = %s, want %s", got.Payload, want)
		}
	}
}

func TestTheTidyIsOneTaskHoweverOftenItIsSwitched(t *testing.T) {
	tasks := &fakeTidyTasks{}
	tidy := tidySwitch(tasks)
	for _, on := range []bool{true, true, false, false, true} {
		status, err := tidy.SetEnabled(context.Background(), tidyOwner, on)
		if err != nil || status.Enabled != on || (status.NextRunAt != nil) != on {
			t.Fatalf("SetEnabled(%v) = %+v, %v", on, status, err)
		}
	}
	if len(tasks.created) != 1 || len(tasks.tasks) != 1 {
		t.Fatalf("created %d, kept %d tasks, want one of each", len(tasks.created), len(tasks.tasks))
	}
}

func TestTurningOffATidyNeverTurnedOnDoesNothing(t *testing.T) {
	tasks := &fakeTidyTasks{}
	status, err := tidySwitch(tasks).SetEnabled(context.Background(), tidyOwner, false)
	if err != nil || status.Enabled || len(tasks.tasks) != 0 {
		t.Fatalf("status = %+v, %v, tasks %d", status, err, len(tasks.tasks))
	}
}

func TestTwoClicksAtOnceReadAsOn(t *testing.T) {
	tasks := &fakeTidyTasks{lost: &cron.Task{ID: "other", Status: "active", TZ: "Europe/Rome", NextRunAt: time.Now()}}
	if status, err := tidySwitch(tasks).SetEnabled(context.Background(), tidyOwner, true); err != nil || !status.Enabled {
		t.Fatalf("status = %+v, %v", status, err)
	}
}

func TestOnlyTheNewestRunSaysTheTidyFailed(t *testing.T) {
	for name, c := range map[string]struct {
		runs []string
		want bool
	}{
		"never run":               {nil, false},
		"the newest failed":       {[]string{"failed", "completed"}, true},
		"an older one failed":     {[]string{"completed", "failed"}, false},
		"running after a failure": {[]string{"running", "failed"}, false},
		"the newest was killed":   {[]string{"unknown_recovery", "completed"}, true},
	} {
		tasks := &fakeTidyTasks{tasks: []cron.Task{{ID: "t1", Status: "active", TZ: "Europe/Rome"}}}
		for _, status := range c.runs {
			tasks.runs = append(tasks.runs, cron.Run{Status: status})
		}
		status, err := tidySwitch(tasks).Status(context.Background(), tidyOwner)
		if err != nil || status.LastRunFailed != c.want {
			t.Errorf("%s: LastRunFailed = %v, %v, want %v", name, status.LastRunFailed, err, c.want)
		}
	}
}

func TestATidyThatCannotBeReadIsAnError(t *testing.T) {
	broken := errors.New("postgres is down")
	tidy := tidySwitch(&fakeTidyTasks{err: broken})
	if _, err := tidy.Status(context.Background(), tidyOwner); !errors.Is(err, broken) {
		t.Errorf("Status err = %v", err)
	}
	if _, err := tidy.SetEnabled(context.Background(), tidyOwner, true); !errors.Is(err, broken) {
		t.Errorf("SetEnabled err = %v", err)
	}
}

func TestWithoutAMemoryServerThereIsNoTidyToSwitch(t *testing.T) {
	if tidy := newMemoryTidy(&chatEnv{cfg: &config.Config{}}); tidy != nil {
		t.Fatalf("tidy = %+v", tidy)
	}
}

// A fact learned while a run was working may have come after the run read that part, so the next run
// looks at what changed since the last completed one started, its own writes included.
func TestTheLastTidyIsTheLastThatCompletedAndTheLastThatSpoke(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 2, 0, 0, 0, time.UTC) }
	ran := func(status, summary string, d int) cron.Run {
		return cron.Run{Status: status, Summary: summary, StartedAt: day(d), CompletedAt: day(d).Add(time.Minute)}
	}
	running := cron.Run{Status: "running"}
	killed := cron.Run{Status: "unknown_recovery"}
	failed := ran("failed", "half a report", 27)
	unchanged := ran("completed", "memory unchanged since the last run", 20)
	clean := ran("completed", "memory checked, nothing to tidy", 13)
	spoke := ran("completed", "Marco è Marco Rossi?", 6)
	for name, c := range map[string]struct {
		runs []cron.Run
		want handlers.TidyRun
	}{
		"the first run":        {[]cron.Run{running}, handlers.TidyRun{}},
		"never completed":      {[]cron.Run{running, failed}, handlers.TidyRun{}},
		"quiet since it spoke": {[]cron.Run{running, failed, unchanged, clean, spoke}, handlers.TidyRun{StartedAt: day(20), Report: "Marco è Marco Rossi?"}},
		"killed since":         {[]cron.Run{running, failed, killed, clean}, handlers.TidyRun{StartedAt: day(13), Interrupted: true}},
		"killed long ago":      {[]cron.Run{running, clean, killed, spoke}, handlers.TidyRun{StartedAt: day(13), Report: "Marco è Marco Rossi?"}},
		"only ever killed":     {[]cron.Run{running, killed}, handlers.TidyRun{Interrupted: true}},
		"never spoke":          {[]cron.Run{clean}, handlers.TidyRun{StartedAt: day(13)}},
	} {
		got, err := tidyHistory{runs: &fakeTidyTasks{runs: c.runs}}.LastTidy(context.Background(), "t1")
		if err != nil || got != c.want {
			t.Errorf("%s: last = %+v, %v, want %+v", name, got, err, c.want)
		}
	}
}
