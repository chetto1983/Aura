//go:build db_integration

package push

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/identityctx"
)

// street is a person with a conversation, and the push service their devices are reached through.
// Every sweep here runs on the real queue; no other package sweeps it.
type street struct {
	t            *testing.T
	pool         *pgxpool.Pool
	store        *Store
	pauses       *askuser.Store
	person, conv string
	// quiet is the end of the person's window; zero is none. waiting overrides the read of a pause.
	quiet   time.Time
	waiting func(token string) (Waiting, error)
	// claimed runs once a pause's notice is claimed, before the pause is read.
	claimed func()
	// runs is how each scheduled run reads.
	runs map[string]func() (RunNotice, error)
	// jobs is how each background job reads.
	jobs map[string]func() (RunNotice, error)

	mu     sync.Mutex
	hits   map[string]int
	status map[string]int
	// answering runs while a device's push service holds the request.
	answering func(device string)
	bodies    map[string][]byte
	ttl       int
}

func newStreet(t *testing.T) *street {
	t.Helper()
	pool := pgtest.MigratedPool(t)
	s := &street{
		t: t, pool: pool, store: testStore(t, pool, "a"), pauses: askuser.New(pool), person: pgtest.SeedIdentity(t, pool, "push"),
		hits: map[string]int{}, status: map[string]int{}, bodies: map[string][]byte{},
		runs: map[string]func() (RunNotice, error){}, jobs: map[string]func() (RunNotice, error){},
	}
	service := httptest.NewTLSServer(http.HandlerFunc(s.serve))
	t.Cleanup(service.Close)
	s.store.client = clientOf(service)
	s.conv = s.conversation()
	return s
}

// clientOf reaches service under the name of any push service.
func clientOf(service *httptest.Server) *http.Client {
	transport := service.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.ServerName = "example.com"
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, service.Listener.Addr().String())
	}
	client := newClient()
	client.Transport = transport
	return client
}

func (s *street) serve(w http.ResponseWriter, r *http.Request) {
	device := path.Base(r.URL.Path)
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.hits[device]++
	s.bodies[device] = body
	s.ttl, _ = strconv.Atoi(r.Header.Get("TTL"))
	status, answering := s.status[device], s.answering
	s.mu.Unlock()
	if answering != nil {
		answering(device)
	}
	if status == 0 {
		status = http.StatusCreated
	}
	w.WriteHeader(status)
}

func (s *street) told(device string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[device]
}

func (s *street) answers(device string, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status[device] = status
}

// device turns the notifications on in one more browser, reached as name.
func (s *street) device(name string) browser {
	s.t.Helper()
	b := newBrowser(s.t)
	b.device.ID, b.device.Endpoint = uuid.NewString(), "https://fcm.googleapis.com/very-secret-endpoint/"+name
	save(s.t, s.store, s.person, b.device)
	return b
}

func (s *street) conversation() string {
	s.t.Helper()
	id := uuid.NewString()
	s.asPerson(`INSERT INTO aura.conversations (id, identity_id) VALUES ($1, $2)`, id, s.person)
	return id
}

func (s *street) asPerson(sql string, args ...any) {
	s.t.Helper()
	if err := db.WithIdentityTxRaw(s.t.Context(), s.pool, s.person, func(tx pgx.Tx) error {
		_, err := tx.Exec(s.t.Context(), sql, args...)
		return err
	}); err != nil {
		s.t.Fatal(err)
	}
}

func (s *street) ctx() context.Context { return identityctx.WithIdentityID(s.t.Context(), s.person) }

func (s *street) question() askuser.InsertParams {
	return askuser.InsertParams{
		Token: uuid.NewString(), ConversationID: s.conv, Kind: "clarification", Question: "Titolo segreto?", ToolCallID: "call",
	}
}

// pause writes a question whose 20 seconds are over.
func (s *street) pause() string {
	s.t.Helper()
	p := s.question()
	if err := s.pauses.Insert(s.ctx(), p); err != nil {
		s.t.Fatal(err)
	}
	s.due(p.Token)
	return p.Token
}

func (s *street) due(token string) {
	s.t.Helper()
	if _, err := s.pool.Exec(s.t.Context(), `UPDATE aura.push_notices SET due_at = now() WHERE ref = $1`, token); err != nil {
		s.t.Fatal(err)
	}
}

func (s *street) answer(token string) {
	s.t.Helper()
	if err := s.pauses.MarkResumed(s.ctx(), token, askuser.ResumeAnswer{Action: askuser.ActionAccept, Content: "sì"}); err != nil {
		s.t.Fatal(err)
	}
}

type queued struct {
	DueIn    float64
	Attempts int
	Told     int
}

// queued is the pause's notice; false when it has none.
func (s *street) queued(token string) (queued, bool) {
	s.t.Helper()
	var n queued
	err := s.pool.QueryRow(s.t.Context(), `SELECT extract(epoch FROM due_at - now()), attempts, cardinality(told)
FROM aura.push_notices WHERE ref = $1`, token).Scan(&n.DueIn, &n.Attempts, &n.Told)
	if errors.Is(err, pgx.ErrNoRows) {
		return queued{}, false
	}
	if err != nil {
		s.t.Fatal(err)
	}
	return n, true
}

func (s *street) gone(token string) {
	s.t.Helper()
	if n, ok := s.queued(token); ok {
		s.t.Errorf("the notice is still queued: %+v", n)
	}
}

func (s *street) waits(token string, dueIn float64, attempts, told int) {
	s.t.Helper()
	n, ok := s.queued(token)
	if !ok {
		s.t.Fatal("the notice is gone")
	}
	if n.DueIn > dueIn || n.DueIn < dueIn-10 || n.Attempts != attempts || n.Told != told {
		s.t.Errorf("the notice is %+v, want due in %.0f s after %d attempts, told to %d", n, dueIn, attempts, told)
	}
}

func (s *street) Waiting(ctx context.Context, identityID, token string) (Waiting, error) {
	if s.waiting != nil {
		return s.waiting(token)
	}
	pause, err := s.pauses.GetByToken(identityctx.WithIdentityID(ctx, identityID), token)
	if errors.Is(err, askuser.ErrPauseNotFound) {
		return Waiting{}, nil
	}
	return Waiting{Open: err == nil, ConversationID: pause.ConversationID}, err
}

func (s *street) Run(_ context.Context, identityID, runID string) (RunNotice, error) {
	if identityID != s.person || s.runs[runID] == nil {
		return RunNotice{}, errors.New("not a run of this street")
	}
	return s.runs[runID]()
}

func (s *street) Job(_ context.Context, identityID, jobID string) (RunNotice, error) {
	if identityID != s.person || s.jobs[jobID] == nil {
		return RunNotice{}, errors.New("not a job of this street")
	}
	return s.jobs[jobID]()
}

func (s *street) sweep() { s.sweepAs(s.t.Context(), s.store) }

func (s *street) sweepAs(ctx context.Context, store *Store) {
	store.NewSweeper(s, s, func(context.Context, string) (time.Time, bool) {
		if s.claimed != nil {
			s.claimed()
		}
		return s.quiet, !s.quiet.IsZero()
	}).SweepNow(ctx)
}
