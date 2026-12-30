//go:build db_integration

package push

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// endedJob is a background job of three workers whose answer was stored, settled twice as two racing
// daemons would: its notice, due now, reads as kind. It returns the notice's ref.
func (s *street) endedJob(kind RunKind) string {
	s.t.Helper()
	key, first := "f-"+uuid.NewString(), ""
	for range 3 {
		id := uuid.NewString()
		s.asPerson(`INSERT INTO aura.ingestion_jobs (id, identity_id, job_type, status, idempotency_key, payload, created_at)
VALUES ($1, $2, 'swarm_delegation', 'succeeded', gen_random_uuid()::text, jsonb_build_object('fanout_key', $3::text, 'conversation_id', $4::text), clock_timestamp())`,
			id, s.person, key, s.conv)
		if first == "" {
			first = id
		}
	}
	person, err := db.ParseUUID("person", s.person)
	if err != nil {
		s.t.Fatal(err)
	}
	for range 2 {
		if err := db.WithIdentityTx(s.t.Context(), s.pool, s.person, func(q *sqlc.Queries) error {
			return q.QueueJobNotice(s.t.Context(), sqlc.QueueJobNoticeParams{IdentityID: person, FanoutKey: key})
		}); err != nil {
			s.t.Fatal(err)
		}
	}
	s.due(first)
	s.jobs[first] = func() (RunNotice, error) { return RunNotice{ConversationID: s.conv, Kind: kind}, nil }
	return first
}

// A job is told once whatever its workers and however often the queue is swept, and opens its chat. It
// is silent while its person is at the cockpit, and a finished one waits for the end of the quiet
// hours, a failed one does not.
func TestAJobIsToldOnce(t *testing.T) {
	s := newStreet(t)
	s.gone(s.endedJob(JobFinished)) // nobody to tell yet
	phone := s.device("phone")

	job := s.endedJob(JobFinished)
	s.tells("at the end of a job", 1)
	s.gone(job)
	s.tells("by one more sweep", 1)
	want := `{"web_push":8030,"notification":{"title":"Lavoro finito","body":"","navigate":"https://aura.example.it/c/` + s.conv +
		`","lang":"it","tag":"job-` + s.conv + `"}}`
	if got := phone.open(t, s.bodies["phone"]); got != want {
		t.Errorf("the phone shows %s, want %s", got, want)
	}

	s.quiet = time.Now().Add(8 * time.Hour)
	finished, failed := s.endedJob(JobFinished), s.endedJob(JobFailed)
	s.tells("in the quiet hours", 2)
	s.gone(failed)
	s.waits(finished, 300, 0, 0)
	s.quiet = time.Time{}
	s.due(finished)
	s.tells("after them", 3)
	s.gone(finished)

	s.store.Ping(s.person)
	for _, kind := range []RunKind{JobFinished, JobFailed} {
		seen := s.endedJob(kind)
		s.tells("in use", 3)
		s.gone(seen)
	}
}
