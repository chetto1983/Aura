//go:build db_integration

package push

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// openRun writes a run of the person's that has ended, as the scheduler leaves it.
func (s *street) openRun() string {
	s.t.Helper()
	id := uuid.NewString()
	if _, err := s.pool.Exec(s.t.Context(), `INSERT INTO aura.agent_job_runs
(id, task_id, status, completed_at, identity_id, task_kind, task_payload, origin_conversation_id)
VALUES ($1, gen_random_uuid(), 'completed', now(), $2, 'agent_job', '{"goal":"obiettivo segreto"}', $3)`, id, s.person, s.conv); err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `SELECT aura.prune_ended_runs($1, 'infinity')`, s.person)
	})
	return id
}

// finished queues a run whose 20 seconds are over, and reads as notice.
func (s *street) finished(notice RunNotice) string {
	s.t.Helper()
	id := s.openRun()
	if err := s.store.QueueRun(s.t.Context(), s.person, id); err != nil {
		s.t.Fatal(err)
	}
	s.due(id)
	s.runs[id] = func() (RunNotice, error) { return notice, nil }
	return id
}

func (s *street) runOf(kind RunKind) RunNotice {
	return RunNotice{ConversationID: s.conv, Kind: kind, Text: "testo segreto"}
}

func (s *street) tells(when string, want int) {
	s.t.Helper()
	s.sweep()
	if n := s.told("phone"); n != want {
		s.t.Errorf("%s the phone was told %d times, want %d", when, n, want)
	}
}

func TestARunQueuesOneNotice(t *testing.T) {
	s, other := newStreet(t), newStreet(t)
	queue := func(person, run string) {
		t.Helper()
		if err := s.store.QueueRun(t.Context(), person, run); err != nil {
			t.Fatal(err)
		}
	}
	run := s.openRun()
	queue(s.person, run)
	s.gone(run)

	phone := s.device("phone").device
	other.device("tablet")
	queue(other.person, run)
	s.gone(run)
	nobodys := uuid.NewString()
	queue(s.person, nobodys)
	s.gone(nobodys)

	var racing sync.WaitGroup
	for range 4 {
		racing.Go(func() {
			if err := s.store.QueueRun(t.Context(), s.person, run); err != nil {
				t.Error(err)
			}
		})
	}
	racing.Wait()
	var notices int
	var person, kind string
	var due, worth time.Duration
	if err := s.pool.QueryRow(t.Context(), `SELECT count(*) OVER (), identity_id, kind, due_at - now(), expires_at - due_at
FROM aura.push_notices WHERE ref = $1`, run).Scan(&notices, &person, &kind, &due, &worth); err != nil {
		t.Fatal(err)
	}
	if notices != 1 || person != s.person || kind != "run" {
		t.Errorf("%d notices of kind %s for %s; want one run for %s", notices, kind, person, s.person)
	}
	if due > 20*time.Second || due < 15*time.Second || worth != 24*time.Hour-20*time.Second {
		t.Errorf("due in %s and worth %s after that; want 20 s and a day in all", due, worth)
	}

	if err := s.store.Remove(t.Context(), s.person, phone.ID); err != nil {
		t.Fatal(err)
	}
	later := s.openRun()
	queue(s.person, later)
	s.gone(later)
	for _, ids := range [][2]string{{"local", run}, {s.person, "run-1"}} {
		if err := s.store.QueueRun(t.Context(), ids[0], ids[1]); err == nil {
			t.Errorf("%v was queued", ids)
		}
	}
}

func TestSweepTellsARunOnce(t *testing.T) {
	s := newStreet(t)
	phone := s.device("phone")
	for kind, want := range map[RunKind]string{
		RunReminder: `"title":"Promemoria","body":"testo segreto"`,
		RunFinished: `"title":"Attività finita","body":""`,
		RunFailed:   `"title":"Attività non riuscita","body":""`,

		RunFollowedMail: `"title":"Mail seguita","body":"testo segreto"`,
	} {
		run := s.finished(s.runOf(kind))
		s.sweep()
		s.gone(run)
		tag := "run-" + s.conv
		if kind == RunReminder || kind == RunFollowedMail {
			tag += "-" + run
		}
		whole := `{"web_push":8030,"notification":{` + want + `,"navigate":"https://aura.example.it/c/` + s.conv +
			`","lang":"it","tag":"` + tag + `"}}`
		if got := phone.open(t, s.bodies["phone"]); got != whole {
			t.Errorf("the phone shows %s, want %s", got, whole)
		}
		if s.ttl < 86350 || s.ttl > 86400 {
			t.Errorf("TTL %d, want what is left of a day", s.ttl)
		}
	}
	s.tells("after four runs and one more sweep", 4)

	early := s.openRun()
	if err := s.store.QueueRun(t.Context(), s.person, early); err != nil {
		t.Fatal(err)
	}
	s.tells("before the 20 seconds are over", 4)
}

// Who is at the cockpit finds the result there. A reminder is an alarm clock: it rings all the same,
// like a card that waits, and so does any run once nobody has touched the page for two minutes.
func TestSweepIsSilentOnARunWhileTheCockpitIsInUse(t *testing.T) {
	s := newStreet(t)
	s.device("phone")
	s.store.Ping(uuid.NewString())
	s.finished(s.runOf(RunFinished))
	s.tells("with somebody else at the cockpit", 1)

	s.store.Ping(s.person)
	for _, kind := range []RunKind{RunFinished, RunFailed, RunFollowedMail} {
		run := s.finished(s.runOf(kind))
		s.tells("in use", 1)
		s.gone(run)
	}
	reminder := s.finished(s.runOf(RunReminder))
	s.tells("in use, of a reminder", 2)
	s.gone(reminder)
	// In the quiet hours too: nothing is kept for the morning.
	s.quiet = time.Now().Add(time.Hour)
	seen := s.finished(s.runOf(RunFinished))
	s.tells("in use, in the quiet hours", 2)
	s.gone(seen)
	reminder = s.finished(s.runOf(RunReminder))
	s.tells("in use, of a reminder in the quiet hours", 3)
	s.gone(reminder)
	s.quiet = time.Time{}
	s.pause()
	s.tells("in use, with a card that waits", 4)

	s.store.mu.Lock()
	s.store.pinged[s.person] = time.Now().Add(-2 * time.Minute)
	s.store.mu.Unlock()
	s.finished(s.runOf(RunFinished))
	s.tells("with the page left open", 5)
}

// The phone is locked while a run works: the last ping is seconds old.
func TestARunIsToldAsSoonAsThePageGoes(t *testing.T) {
	s := newStreet(t)
	s.device("phone")
	s.store.Ping(s.person)
	s.store.Away(s.person)
	s.finished(s.runOf(RunFailed))
	s.tells("with the page gone", 1)
	s.store.Ping(s.person)
	s.finished(s.runOf(RunFailed))
	s.tells("with the person back", 1)
}

func TestSweepHoldsAFinishedTaskInQuietHours(t *testing.T) {
	s := newStreet(t)
	s.device("phone")
	s.quiet = time.Now().Add(8 * time.Hour)
	mail := s.finished(s.runOf(RunFollowedMail))
	task, reminder, failure := s.finished(s.runOf(RunFinished)), s.finished(s.runOf(RunReminder)), s.finished(s.runOf(RunFailed))
	s.tells("in the quiet hours", 2)
	s.gone(reminder)
	s.gone(failure)
	s.waits(task, 300, 0, 0)
	s.waits(mail, 300, 0, 0)
	s.quiet = time.Time{}
	s.due(task)
	s.tells("after them", 3)
	s.gone(task)
	s.due(mail)
	s.tells("after them, of a followed mail", 4)
	s.gone(mail)
}

func TestSweepIsSilentOnARunItCannotTell(t *testing.T) {
	s := newStreet(t)
	log := captureLog(t)
	s.device("phone")
	// Its conversation was deleted, or the run is gone.
	gone := s.finished(RunNotice{Kind: RunReminder, Text: "testo segreto"})
	s.tells("of a run that is gone", 0)
	s.gone(gone)

	unread := s.finished(RunNotice{})
	s.runs[unread] = func() (RunNotice, error) { return s.runOf(RunReminder), errors.New("no database") }
	s.tells("of a run it cannot read", 0)
	s.waits(unread, 30, 1, 0)
	s.runs[unread] = func() (RunNotice, error) { panic("testo segreto") }
	s.due(unread)
	s.tells("of a run whose read panics", 0)
	s.waits(unread, 60, 2, 0)
	s.runs[unread] = func() (RunNotice, error) { return s.runOf(RunReminder), nil }
	s.due(unread)
	s.tells("once it reads", 1)
	s.gone(unread)

	s.answers("phone", http.StatusInternalServerError)
	s.finished(s.runOf(RunReminder))
	s.tells("by a push service that fails", 2)
	if strings.Contains(log.String(), "segreto") {
		t.Errorf("the log holds a run's words: %s", log)
	}
}

// Aura restarts between the queue and the send, and two of her sweep at once.
func TestARunQueuedBeforeARestartIsToldOnce(t *testing.T) {
	s := newStreet(t)
	s.device("phone")
	s.store.Ping(s.person)
	const runs = 12
	for range runs {
		s.finished(s.runOf(RunFinished))
	}
	var sweeps sync.WaitGroup
	for range 2 {
		restarted := testStore(t, s.pool, "a")
		restarted.client = s.store.client
		sweeps.Go(func() { s.sweepAs(t.Context(), restarted) })
	}
	sweeps.Wait()
	if n := s.told("phone"); n != runs {
		t.Errorf("%d runs were told %d times", runs, n)
	}
}

// What was queued for a person before their account was disabled is not sent to them after it, a card
// that waits included. Their account given back, what is still fresh goes.
func TestSweepTellsNothingToADisabledPerson(t *testing.T) {
	s, other := newStreet(t), newStreet(t)
	s.device("phone")
	disabled := func(at any) {
		t.Helper()
		if _, err := s.pool.Exec(t.Context(), `UPDATE aura.identities SET deactivated_at = $2 WHERE id = $1`, s.person, at); err != nil {
			t.Fatal(err)
		}
	}
	mail := s.finished(s.runOf(RunFollowedMail))
	s.pause()
	disabled(time.Now())
	s.tells("disabled", 0)
	other.device("tablet")
	other.finished(other.runOf(RunFollowedMail))
	other.sweep()
	if n := other.told("tablet"); n != 1 {
		t.Errorf("another person was told %d times, want 1", n)
	}
	disabled(nil)
	s.tells("given back", 2)
	s.gone(mail)
}
