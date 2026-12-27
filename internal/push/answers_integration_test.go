//go:build db_integration

package push

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// onQuery runs as a query begins; true makes that query fail.
type onQuery func(sql string) (fail bool)

func (f onQuery) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if f(q.SQL) {
		failed, cancel := context.WithCancel(ctx)
		cancel()
		return failed
	}
	return ctx
}

func (onQuery) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// watched is the street's store over a pool whose queries see runs on.
func (s *street) watched(see onQuery) *Store {
	s.t.Helper()
	config := s.pool.Config()
	config.ConnConfig.Tracer = see
	pool, err := pgxpool.NewWithConfig(s.t.Context(), config)
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(pool.Close)
	store := testStore(s.t, pool, "a")
	store.client = s.store.client
	return store
}

func (s *street) failingFor(since string) {
	s.t.Helper()
	s.asPerson(`UPDATE aura.push_devices SET failing_since = now() - $1::text::interval`, since)
}

// A push service that is busy, or that Aura cannot reach, refused nobody: the device stays, and the
// notice with it.
func TestOnlyARefusalDropsADevice(t *testing.T) {
	s := newStreet(t)
	s.device("phone")
	s.failingFor("8 days")
	token := s.pause()
	stays := func(why string) {
		t.Helper()
		s.due(token)
		s.sweep()
		if list := listed(t, s.store, s.person); len(list) != 1 || time.Since(list[0].FailingSince) < 7*24*time.Hour {
			t.Fatalf("after %s the list is %+v, want the device still failing for eight days", why, list)
		}
		if n, ok := s.queued(token); !ok || n.Attempts == 0 || n.Told != 0 {
			t.Fatalf("after %s the notice is %+v, queued %t; want it to be tried again", why, n, ok)
		}
	}
	for _, status := range []int{http.StatusServiceUnavailable, http.StatusRequestTimeout, http.StatusTooManyRequests} {
		s.answers("phone", status)
		stays(http.StatusText(status))
	}
	working := s.store.client.Transport
	s.store.client.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network is unreachable")
	})
	stays("a transport error")
	s.store.client.Transport = working

	s.answers("phone", http.StatusForbidden)
	s.due(token)
	s.sweep()
	if list := listed(t, s.store, s.person); len(list) != 0 {
		t.Errorf("after a refusal the list is %+v, want the device dropped", list)
	}
	s.gone(token)
}

// A send Aura could not even begin says nothing of the device.
func TestAurasOwnFailureIsNotTheDevices(t *testing.T) {
	s := newStreet(t)
	phone := s.device("phone").device
	noKeys := s.watched(func(sql string) bool { return strings.Contains(sql, "GetPushKeys") })
	for _, since := range []string{"", "8 days"} {
		if since != "" {
			s.failingFor(since)
		}
		before := listed(t, s.store, s.person)
		if err := noKeys.Tell(t.Context(), s.person, phone, Message{Title: "x"}); err == nil {
			t.Fatal("a notice was sent without the install's keys")
		}
		if after := listed(t, s.store, s.person); len(after) != 1 || after[0] != before[0] {
			t.Errorf("a failed read of the keys changed the device from %+v to %+v", before, after)
		}
	}
	if n := s.told("phone"); n != 0 {
		t.Errorf("the phone was sent to %d times", n)
	}
}

// Two notices go to one device at once: the one that fails ends after the other was taken.
func TestAFailureOlderThanASuccessIsForgotten(t *testing.T) {
	s := newStreet(t)
	phone := s.device("phone").device
	tell := func() error { return s.store.Tell(t.Context(), s.person, phone, Message{Title: "x"}) }
	s.answers("phone", http.StatusServiceUnavailable)
	s.answering = func(string) {
		s.mu.Lock()
		s.answering, s.status["phone"] = nil, http.StatusCreated
		s.mu.Unlock()
		if err := tell(); err != nil {
			t.Errorf("the second notice: %v", err)
		}
	}
	if err := tell(); err == nil {
		t.Fatal("the first notice did not fail")
	}
	if got := listed(t, s.store, s.person); len(got) != 1 || got[0].ReachedAt.IsZero() || !got[0].FailingSince.IsZero() {
		t.Errorf("the device reads %+v, want it reached and not failing", got)
	}
	s.answers("phone", http.StatusServiceUnavailable)
	if err := tell(); err == nil {
		t.Fatal("the third notice did not fail")
	}
	if got := listed(t, s.store, s.person); len(got) != 1 || got[0].FailingSince.IsZero() {
		t.Errorf("after a later failure the device reads %+v, want it failing", got)
	}
}

func TestAnEmptyQueueIsAskedOnce(t *testing.T) {
	s := newStreet(t)
	claims := make(chan struct{}, 4*sweepLoops)
	store := s.watched(func(sql string) bool {
		if strings.Contains(sql, "ClaimPushNotice") {
			claims <- struct{}{}
		}
		return false
	})
	s.sweepAs(t.Context(), store)
	if n := len(claims); n != 1 {
		t.Errorf("an empty queue was claimed from %d times, want once", n)
	}
}
