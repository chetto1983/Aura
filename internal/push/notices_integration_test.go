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

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

func TestAPauseQueuesOneNotice(t *testing.T) {
	s := newStreet(t)
	insertTx := func(p askuser.InsertParams, after error) error {
		return db.WithIdentityTx(t.Context(), s.pool, s.person, func(q *sqlc.Queries) error {
			if err := s.pauses.InsertTx(t.Context(), q, p); err != nil {
				return err
			}
			return after
		})
	}
	writers := map[string]func(askuser.InsertParams) error{
		"Insert":   func(p askuser.InsertParams) error { return s.pauses.Insert(s.ctx(), p) },
		"InsertTx": func(p askuser.InsertParams) error { return insertTx(p, nil) },
	}
	for name, write := range writers {
		p := s.question()
		if err := write(p); err != nil {
			t.Fatalf("%s without a device: %v", name, err)
		}
		s.gone(p.Token)
	}

	other := newStreet(t)
	s.device("phone")
	s.device("computer")
	for name, write := range writers {
		p := s.question()
		if err := write(p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var person string
		var due, worth time.Duration
		if err := db.WithIdentityTxRaw(t.Context(), s.pool, s.person, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT n.identity_id, n.due_at - p.created_at, n.expires_at - p.created_at
FROM aura.push_notices n JOIN aura.paused_states p ON p.token = n.ref WHERE p.token = $1`, p.Token).Scan(&person, &due, &worth)
		}); err != nil {
			t.Fatalf("%s: read the notice: %v", name, err)
		}
		if person != s.person || due != 20*time.Second || worth != 24*time.Hour {
			t.Errorf("%s: due after %s, worth %s, for %s; want 20s, 24h, %s", name, due, worth, person, s.person)
		}
	}

	rolledBack := s.question()
	if err := insertTx(rolledBack, errors.New("the turn did not land")); err == nil {
		t.Fatal("the transaction committed")
	}
	s.gone(rolledBack.Token)

	// Another person's device queues nothing for this one.
	p := other.question()
	if err := other.pauses.Insert(other.ctx(), p); err != nil {
		t.Fatal(err)
	}
	other.gone(p.Token)
}

// A notice that cannot be queued takes its pause with it: there is no pause that says nothing.
func TestAPauseIsNeverHalfWritten(t *testing.T) {
	s := newStreet(t)
	s.device("phone")
	p := s.question()
	if _, err := s.pool.Exec(t.Context(), `INSERT INTO aura.push_notices (identity_id, kind, ref, due_at, expires_at)
VALUES ($1, 'waiting', $2, now() + interval '1 hour', now() + interval '1 hour')`, s.person, p.Token); err != nil {
		t.Fatal(err)
	}
	if err := s.pauses.Insert(s.ctx(), p); err == nil {
		t.Fatal("the pause was written without its notice")
	}
	if _, err := s.pauses.GetByToken(s.ctx(), p.Token); !errors.Is(err, askuser.ErrPauseNotFound) {
		t.Errorf("the refused pause reads %v, want not found", err)
	}
}

func TestSweepTellsAnOpenPauseOnce(t *testing.T) {
	s := newStreet(t)
	phone, token := s.device("phone"), s.pause()
	s.sweep()
	s.gone(token)
	const want = `{"web_push":8030,"notification":{"title":"Aura ha una domanda per te","body":"",` +
		`"navigate":"https://aura.example.it/c/CONV","lang":"it","tag":"waiting-CONV"}}`
	if got := phone.open(t, s.bodies["phone"]); got != strings.ReplaceAll(want, "CONV", s.conv) {
		t.Errorf("the phone shows %s", got)
	}
	// 24 hours less the moment since the pause was written.
	if s.ttl < 86390 || s.ttl > 86400 {
		t.Errorf("TTL %d, want what is left of a day", s.ttl)
	}
	s.sweep()
	if n := s.told("phone"); n != 1 {
		t.Errorf("the phone was told %d times, want once", n)
	}

	early := s.question()
	if err := s.pauses.Insert(s.ctx(), early); err != nil {
		t.Fatal(err)
	}
	s.sweep()
	if n := s.told("phone"); n != 1 {
		t.Error("a pause was told before its 20 seconds were over")
	}
}

func TestSweepIsSilentOnAnAnsweredPause(t *testing.T) {
	s := newStreet(t)
	for name, act := range map[string]func(token string){
		"answered before the sweep":         func(token string) { s.answer(token) },
		"answered after the claim":          func(token string) { s.claimed = func() { s.answer(token) } },
		"deleted with its conversation":     func(string) { s.asPerson(`DELETE FROM aura.conversations WHERE id = $1`, s.conv) },
		"its devices all removed meanwhile": func(string) { s.asPerson(`DELETE FROM aura.push_devices`) },
	} {
		t.Run(name, func(t *testing.T) {
			s.conv = s.conversation()
			s.device("phone")
			token := s.pause()
			act(token)
			s.sweep()
			s.claimed = nil
			s.gone(token)
		})
	}
	if n := s.told("phone"); n != 0 {
		t.Errorf("the phone was told %d times of pauses nobody can answer", n)
	}
}

// The push service keeps a notice for a phone that is off only while its card can be answered.
func TestSweepSendsForAsLongAsTheCardStands(t *testing.T) {
	const day = 24 * 60 * 60
	for name, c := range map[string]struct {
		closesIn time.Duration
		none     bool
		ttl      int
	}{
		"a draft with 30 minutes left":    {closesIn: 30 * time.Minute, ttl: 30 * 60},
		"no moment of its own":            {none: true, ttl: day},
		"a moment after the notice's own": {closesIn: 48 * time.Hour, ttl: day},
		"it closes now":                   {},
		"it closed a minute ago":          {closesIn: -time.Minute},
		"less than a second left":         {closesIn: 900 * time.Millisecond},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStreet(t)
			s.device("phone")
			token := s.pause()
			s.waiting = func(string) (Waiting, error) {
				w := Waiting{Open: true, ConversationID: s.conv, Kind: WaitingDraft}
				if !c.none {
					w.Closes = time.Now().Add(c.closesIn)
				}
				return w, nil
			}
			s.sweep()
			s.gone(token)
			if n := s.told("phone"); (n == 1) != (c.ttl > 0) {
				t.Errorf("the phone was told %d times", n)
			}
			if s.ttl > c.ttl || s.ttl < c.ttl-10 {
				t.Errorf("TTL %d, want at most %d and close to it", s.ttl, c.ttl)
			}
		})
	}
}

func TestSweepIsSilentOnAPauseItCannotRead(t *testing.T) {
	s := newStreet(t)
	s.device("phone")
	token := s.pause()
	s.waiting = func(string) (Waiting, error) { return Waiting{Open: true}, errors.New("no database") }
	s.sweep()
	if n := s.told("phone"); n != 0 {
		t.Fatal("a pause that could not be read was told")
	}
	s.waits(token, 30, 1, 0)
	s.waiting = nil
	s.due(token)
	s.sweep()
	if n := s.told("phone"); n != 1 {
		t.Errorf("once readable the pause was told %d times, want once", n)
	}
}

func TestSweepHoldsInQuietHours(t *testing.T) {
	s := newStreet(t)
	s.device("phone")
	open, answered := s.pause(), s.pause()
	s.quiet = time.Now().Add(8 * time.Hour)
	s.sweep()
	s.waits(open, 300, 0, 0)
	s.quiet = time.Now().Add(90 * time.Second)
	s.due(open)
	s.sweep()
	s.waits(open, 90, 0, 0)
	if n := s.told("phone"); n != 0 {
		t.Fatalf("the phone was told %d times in the quiet hours", n)
	}
	s.answer(answered)
	s.quiet = time.Time{}
	s.due(open)
	s.due(answered)
	s.sweep()
	if n := s.told("phone"); n != 1 {
		t.Errorf("after the window the phone was told %d times, want the open pause alone", n)
	}
	s.gone(open)
	s.gone(answered)
}

func TestSweepAnswersThePushService(t *testing.T) {
	t.Run("a device that is gone leaves, the others are told", func(t *testing.T) {
		s := newStreet(t)
		s.device("gone")
		phone := s.device("phone")
		s.answers("gone", http.StatusGone)
		token := s.pause()
		s.sweep()
		s.gone(token)
		if got := devices(t, s.store, s.person); s.told("phone") != 1 || len(got) != 1 || got[0] != phone.device {
			t.Errorf("told %d times, devices %+v; want the phone told and alone", s.told("phone"), got)
		}
	})
	t.Run("a subscription renewed meanwhile stays", func(t *testing.T) {
		s := newStreet(t)
		renewed := s.device("phone").device
		renewed.Endpoint = newBrowser(t).device.Endpoint
		s.answers("phone", http.StatusNotFound)
		s.answering = func(string) { save(t, s.store, s.person, renewed) }
		s.pause()
		s.sweep()
		if got := devices(t, s.store, s.person); len(got) != 1 || got[0] != renewed {
			t.Errorf("devices %+v, want the renewed one", got)
		}
	})
	t.Run("only the device that failed is tried again", func(t *testing.T) {
		s := newStreet(t)
		s.device("phone")
		s.device("computer")
		s.answers("computer", http.StatusServiceUnavailable)
		token := s.pause()
		s.sweep()
		s.waits(token, 30, 1, 1)
		s.due(token)
		// Another process: what is owed is on the row.
		again := testStore(t, s.pool, "a")
		again.client = s.store.client
		s.sweepAs(t.Context(), again)
		s.waits(token, 60, 2, 1)
		s.answers("computer", http.StatusCreated)
		s.due(token)
		s.sweep()
		s.gone(token)
		if phone, computer := s.told("phone"), s.told("computer"); phone != 1 || computer != 3 {
			t.Errorf("the phone was told %d times and the computer tried %d; want 1 and 3", phone, computer)
		}
	})
	t.Run("a device removed while it is owed keeps nothing alive", func(t *testing.T) {
		s := newStreet(t)
		s.device("phone")
		computer := s.device("computer").device
		s.answers("computer", http.StatusTooManyRequests)
		token := s.pause()
		s.sweep()
		if err := s.store.Remove(t.Context(), s.person, computer.ID); err != nil {
			t.Fatal(err)
		}
		s.due(token)
		s.sweep()
		s.gone(token)
		if phone, computer := s.told("phone"), s.told("computer"); phone != 1 || computer != 1 {
			t.Errorf("the phone was told %d times and the computer tried %d; want 1 and 1", phone, computer)
		}
	})
}

// A daemon killed while one device's service hangs has already written who was told.
func TestSweepRemembersEachDeviceAsItIsTold(t *testing.T) {
	s := newStreet(t)
	s.device("phone")
	s.device("computer")
	token := s.pause()
	s.answering = func(device string) {
		if device != "computer" {
			return
		}
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if n, _ := s.queued(token); n.Told == 1 {
				// Given back after a minute, should this process die now.
				s.waits(token, 60, 0, 1)
				return
			}
		}
		t.Error("with one device still hanging, the other's notice is not on record")
	}
	s.sweep()
	s.gone(token)
}

func TestTwoSweepsSendOnce(t *testing.T) {
	s := newStreet(t)
	s.device("phone")
	const pauses = 12
	for range pauses {
		s.pause()
	}
	var sweeps sync.WaitGroup
	for range 2 {
		store := testStore(t, s.pool, "a")
		store.client = s.store.client
		sweeps.Go(func() { s.sweepAs(t.Context(), store) })
	}
	sweeps.Wait()
	if n := s.told("phone"); n != pauses {
		t.Errorf("two sweeps told %d pauses %d times", pauses, n)
	}

	// One that starts while the other waits for the push service finds nothing due.
	token := s.pause()
	s.answering = func(string) { s.sweep() }
	s.sweep()
	s.gone(token)
	if n := s.told("phone"); n != pauses+1 {
		t.Errorf("a sweep inside a send told it again: %d, want %d", n, pauses+1)
	}
}

func TestSweepLogsNoWords(t *testing.T) {
	s := newStreet(t)
	log := captureLog(t)
	s.waiting = func(string) (Waiting, error) {
		return Waiting{Open: true, ConversationID: s.conv, Kind: WaitingApproval, Title: "Titolo segreto"}, nil
	}
	s.device("phone")
	s.answers("phone", http.StatusInternalServerError)
	token := s.pause()
	s.sweep()
	var id string
	if err := s.pool.QueryRow(t.Context(), `SELECT id FROM aura.push_notices WHERE ref = $1`, token).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{id, "fcm.googleapis.com", "500"} {
		if !strings.Contains(log.String(), word) {
			t.Errorf("the log does not say %s: %s", word, log)
		}
	}

	s.answers("phone", http.StatusGone)
	s.due(token)
	s.sweep()
	s.device("phone")
	working := s.store.client.Transport
	for _, broken := range []roundTrip{
		func(*http.Request) (*http.Response, error) { return nil, errors.New("connection refused") },
		func(r *http.Request) (*http.Response, error) { panic("Titolo segreto " + r.URL.String()) },
	} {
		s.store.client.Transport = broken
		token = s.pause()
		s.sweep()
		s.waits(token, 30, 1, 0)
	}
	s.store.client.Transport = working
	if !strings.Contains(log.String(), "connection refused") || !strings.Contains(log.String(), "panic") {
		t.Errorf("the log says %s, want why each send failed", log)
	}
	for _, secret := range []string{"segreto", "very-secret-endpoint"} {
		if strings.Contains(log.String(), secret) {
			t.Errorf("the log holds %q: %s", secret, log)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// One notice that panics is tried again; the ones after it are still told.
func TestSweepOutlivesAPanic(t *testing.T) {
	s := newStreet(t)
	captureLog(t)
	s.device("phone")
	bad, good := s.pause(), s.pause()
	s.waiting = func(token string) (Waiting, error) {
		if token == bad {
			panic("a reader's defect")
		}
		return Waiting{Open: true, ConversationID: s.conv}, nil
	}
	s.sweep()
	s.waits(bad, 30, 1, 0)
	s.gone(good)
	if n := s.told("phone"); n != 1 {
		t.Errorf("the phone was told %d times, want the good one", n)
	}
}

// Aura stopping cuts a send that hangs: the notice stays, and comes due again after the restart.
func TestSweepStopsWithAura(t *testing.T) {
	s := newStreet(t)
	captureLog(t)
	s.device("phone")
	tokens := make([]string, sweepLoops+1)
	for i := range tokens {
		tokens[i] = s.pause()
	}
	ctx, stop := context.WithCancel(t.Context())
	release := make(chan struct{})
	s.answering = func(string) {
		if s.told("phone") == sweepLoops {
			stop()
		}
		<-release
	}
	started := time.Now()
	s.sweepAs(ctx, s.store)
	close(release)
	if took := time.Since(started); took > 5*time.Second {
		t.Errorf("the sweep stopped after %s", took)
	}
	if n := s.told("phone"); n != sweepLoops {
		t.Errorf("%d sends began, want no other after the stop", n)
	}
	for _, token := range tokens[:sweepLoops] {
		s.waits(token, 30, 1, 0)
	}
	s.waits(tokens[sweepLoops], 0, 0, 0)
	if got := listed(t, s.store, s.person); len(got) != 1 || !got[0].FailingSince.IsZero() {
		t.Errorf("a send Aura cut off counts against its device: %+v", got)
	}
}

// The queue's own clock, held still by one transaction.
func TestNoticeClock(t *testing.T) {
	s := newStreet(t)
	tx, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	q := sqlc.New(tx)
	insert := func(due, expires string) {
		t.Helper()
		if _, err := tx.Exec(t.Context(), `DELETE FROM aura.push_notices`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO aura.push_notices (identity_id, kind, ref, due_at, expires_at)
VALUES ($1, 'waiting', gen_random_uuid(), now() + $2::text::interval, now() + $3::text::interval)`, s.person, due, expires); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		due, expires string
		claimed      bool
		left         int
	}{
		{"0", "1 hour", true, 1},
		{"1 microsecond", "1 hour", false, 1},
		{"0", "0", false, 0},
		{"0", "1 microsecond", true, 1},
	} {
		insert(c.due, c.expires)
		if err := q.DeleteExpiredPushNotices(t.Context()); err != nil {
			t.Fatal(err)
		}
		row, err := q.ClaimPushNotice(t.Context())
		if claimed := err == nil; claimed != c.claimed || (!claimed && !errors.Is(err, pgx.ErrNoRows)) || row.SecondsLeft < 0 {
			t.Errorf("due in %s, worth %s: claimed %+v, %v; want %t", c.due, c.expires, row, err, c.claimed)
		}
		var left int
		if err := tx.QueryRow(t.Context(), `SELECT count(*) FROM aura.push_notices`).Scan(&left); err != nil || left != c.left {
			t.Errorf("due in %s, worth %s: %d left, %v; want %d", c.due, c.expires, left, err, c.left)
		}
	}

	insert("0", "1 day")
	row, err := q.ClaimPushNotice(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// A window that ends now holds nothing: the notice is due again in this very instant.
	var now pgtype.Timestamptz
	if err := tx.QueryRow(t.Context(), `SELECT now()`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	if err := q.HoldPushNotice(t.Context(), sqlc.HoldPushNoticeParams{ID: row.ID, QuietUntil: now}); err != nil {
		t.Fatal(err)
	}
	if again, err := q.ClaimPushNotice(t.Context()); err != nil || again.ID != row.ID {
		t.Errorf("after a window ending now: claimed %+v, %v; want the same notice", again, err)
	}
	for i, want := range []time.Duration{
		30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 5 * time.Minute, 5 * time.Minute,
	} {
		if err := q.RetryPushNotice(t.Context(), row.ID); err != nil {
			t.Fatal(err)
		}
		var wait time.Duration
		if err := tx.QueryRow(t.Context(), `SELECT due_at - now() FROM aura.push_notices`).Scan(&wait); err != nil || wait != want {
			t.Errorf("after failure %d the wait is %s, %v; want %s", i+1, wait, err, want)
		}
	}
}
