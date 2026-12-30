package push

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// kindRun is the notice of a scheduled run and kindJob of a background job; every other one is of a
// pause.
const (
	kindRun = "run"
	kindJob = "job"
)

// RunKind is what a run or a job has to say, a finished task unless it is one of the others.
type RunKind int

// The kinds a locked screen tells apart.
const (
	RunFinished RunKind = iota
	RunReminder
	RunFailed
	RunFollowedMail
	JobFinished
	JobFailed
)

// RunNotice is a scheduled run, or a background job, as a notice tells it. ConversationID is where its
// result was written, empty when there is nothing to tell any more. Text is a reminder's own words, or
// the line the chat shows of a followed mail; no other kind shows any.
type RunNotice struct {
	ConversationID string
	Kind           RunKind
	Text           string
}

// RunReader reads one of the person's scheduled runs, or one of their background jobs by its first
// worker. An error means it could not be read, and nothing is told.
type RunReader interface {
	Run(ctx context.Context, identityID, runID string) (RunNotice, error)
	Job(ctx context.Context, identityID, jobID string) (RunNotice, error)
}

// textRunes is how much of a notice's words a locked screen shows.
const textRunes = 120

// QueueRun has the person's devices told of a run whose result is in its conversation, 20 seconds
// from now so that a cockpit in use has the time to say so. Without a device, or for a run that is
// not theirs, it queues nothing.
func (s *Store) QueueRun(ctx context.Context, identityID, runID string) error {
	person, run, err := parseIDs(identityID, runID)
	if err != nil {
		return err
	}
	err = db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		return q.QueueRunNotice(ctx, sqlc.QueueRunNoticeParams{IdentityID: person, RunID: run})
	})
	if err != nil {
		return fmt.Errorf("push: queue the run: %w", err)
	}
	return nil
}

// tellRun tells a run or a job. A reminder is told always, like an alarm clock: whoever is at the
// cockpit may have another page of it open. Any other run, or a job, is not told while its person uses
// the cockpit, where its result waits. A finished one and a followed mail wait for the end of the quiet
// hours; a reminder and a failure do not.
func (w sweeper) tellRun(ctx context.Context, notice sqlc.ClaimPushNoticeRow) (quietUntil time.Time, err error) {
	owed, err := w.owed(ctx, notice)
	if err != nil || len(owed) == 0 {
		return time.Time{}, err
	}
	person := notice.IdentityID.String()
	read := w.runs.Run
	if notice.Kind == kindJob {
		read = w.runs.Job
	}
	run, err := read(ctx, person, notice.Ref.String())
	if err != nil || run.ConversationID == "" {
		return time.Time{}, err
	}
	if run.Kind != RunReminder && w.InUse(person) {
		return time.Time{}, nil
	}
	if run.Kind != RunReminder && run.Kind != RunFailed && run.Kind != JobFailed {
		if until, quiet := w.quietEnd(ctx, person); quiet {
			return until, nil
		}
	}
	return time.Time{}, w.send(ctx, notice, owed, run.message(notice.Ref.String(), time.Duration(notice.SecondsLeft)*time.Second))
}

func (r RunNotice) message(runID string, ttl time.Duration) Message {
	m := Message{
		Title: "Attività finita", Path: "/c/" + r.ConversationID, Tag: "run-" + r.ConversationID,
		// A phone asleep may show a notice of less urgency only when it wakes, in the quiet hours.
		Urgent: true, TTL: ttl,
	}
	switch r.Kind {
	case RunReminder:
		// Its words are what it is for, so nothing takes its place.
		m.Tag += "-" + runID
		m.Title, m.Body = "Promemoria", utf8cut.EllipsizeRunes(strings.Join(strings.Fields(r.Text), " "), textRunes)
	case RunFollowedMail:
		m.Tag += "-" + runID
		// OneLine, unlike a reminder: these are other people's words.
		m.Title, m.Body = "Mail seguita", utf8cut.EllipsizeRunes(utf8cut.OneLine(r.Text), textRunes)
	case RunFailed:
		m.Title = "Attività non riuscita"
	case JobFinished:
		m.Title, m.Tag = "Lavoro finito", "job-"+r.ConversationID
	case JobFailed:
		m.Title, m.Tag = "Lavoro non riuscito", "job-"+r.ConversationID
	}
	return m
}
