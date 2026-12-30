package push

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// WaitingKind is what a pause asks of the person: a question, unless it is one of the other two.
type WaitingKind int

// The kinds a locked screen tells apart.
const (
	WaitingQuestion WaitingKind = iota
	WaitingApproval
	WaitingDraft
)

// Waiting is a pause as a notice tells it. Title is the declared title of the tool an approval is
// about, empty when it has none. Closes is when the pause can no longer be answered, zero when it
// has no such moment.
type Waiting struct {
	Open           bool
	ConversationID string
	Kind           WaitingKind
	Title          string
	Closes         time.Time
}

// WaitingReader reads one of the person's pauses. A pause that is answered, expired or gone is not
// Open; an error means it could not be read, and nothing is told.
type WaitingReader interface {
	Waiting(ctx context.Context, identityID, pauseToken string) (Waiting, error)
}

const (
	sweepInterval = 5 * time.Second
	// sweepLoops is how many notices go at a time, so that a push service that hangs holds one of
	// them and not the others.
	sweepLoops = 8
	// sweepMax bounds one sweep, all its loops together.
	sweepMax = 100
	// noticeBudget bounds one notice, and settleBudget each of the three writes after it: together
	// they stay under the minute ClaimPushNotice takes it for.
	noticeBudget = 30 * time.Second
	settleBudget = 5 * time.Second
)

// sweeper tells people's devices what waits for them and what Aura finished.
type sweeper struct {
	*Store
	read     WaitingReader
	runs     RunReader
	quietEnd func(ctx context.Context, identityID string) (time.Time, bool)
}

// NewSweeper is the worker that tells people's devices what waits for them and what Aura finished.
// quietEnd is the end of the person's "Non disturbare" when it is on now.
func (s *Store) NewSweeper(read WaitingReader, runs RunReader, quietEnd func(context.Context, string) (time.Time, bool)) *conversations.Sweeper {
	w := sweeper{Store: s, read: read, runs: runs, quietEnd: quietEnd}
	return conversations.NewSweeper(conversations.SweeperConfig{Interval: sweepInterval, Sweep: w.sweep})
}

func (w sweeper) sweep(ctx context.Context) {
	q := sqlc.New(w.pool)
	if err := q.DeleteExpiredPushNotices(ctx); err != nil {
		slog.Warn("push: the notices could not be read", "err", err)
		return
	}
	// Most sweeps find nothing due: the other loops start only after a first notice.
	first, due := claim(ctx, q)
	if !due {
		return
	}
	var taken atomic.Int32
	taken.Store(1)
	settleRest := func() {
		for taken.Add(1) <= sweepMax {
			notice, due := claim(ctx, q)
			if !due {
				return
			}
			w.settle(ctx, notice)
		}
	}
	var loops sync.WaitGroup
	for range sweepLoops - 1 {
		loops.Go(settleRest)
	}
	w.settle(ctx, first)
	settleRest()
	loops.Wait()
}

// claim takes a notice that is due; false when there is none to take.
func claim(ctx context.Context, q *sqlc.Queries) (sqlc.ClaimPushNoticeRow, bool) {
	notice, err := q.ClaimPushNotice(ctx)
	if errors.Is(err, pgx.ErrNoRows) || ctx.Err() != nil {
		return sqlc.ClaimPushNoticeRow{}, false
	}
	if err != nil {
		slog.Warn("push: the notices could not be read", "err", err)
		return sqlc.ClaimPushNoticeRow{}, false
	}
	return notice, true
}

// settle tells a claimed notice and writes what became of it: done, held by the quiet hours, or to
// be tried again.
func (w sweeper) settle(ctx context.Context, notice sqlc.ClaimPushNoticeRow) {
	var quietUntil time.Time
	err := safely(func() (err error) {
		ctx, cancel := context.WithTimeout(ctx, noticeBudget)
		defer cancel()
		if notice.Kind == kindRun || notice.Kind == kindJob {
			quietUntil, err = w.tellRun(ctx, notice)
		} else {
			quietUntil, err = w.tellWaiting(ctx, notice)
		}
		return err
	})
	ctx, cancel := afterwards(ctx)
	defer cancel()
	q := sqlc.New(w.pool)
	switch {
	case err != nil:
		slog.Warn("push: a notice will be tried again", "notice", notice.ID.String(), "err", err)
		err = q.RetryPushNotice(ctx, notice.ID)
	case !quietUntil.IsZero():
		err = q.HoldPushNotice(ctx, sqlc.HoldPushNoticeParams{
			ID: notice.ID, QuietUntil: pgtype.Timestamptz{Time: quietUntil, Valid: true},
		})
	default:
		err = q.DeletePushNotice(ctx, notice.ID)
	}
	if err != nil {
		slog.Warn("push: what became of a notice was not kept", "notice", notice.ID.String(), "err", err)
	}
}

// tellWaiting tells a pause, unless the quiet hours hold it. The pause is read last, with nothing
// left to do but send.
func (w sweeper) tellWaiting(ctx context.Context, notice sqlc.ClaimPushNoticeRow) (quietUntil time.Time, err error) {
	person := notice.IdentityID.String()
	if until, quiet := w.quietEnd(ctx, person); quiet {
		return until, nil
	}
	owed, err := w.owed(ctx, notice)
	if err != nil || len(owed) == 0 {
		return time.Time{}, err
	}
	waiting, err := w.read.Waiting(ctx, person, notice.Ref.String())
	if err != nil || !waiting.Open {
		return time.Time{}, err
	}
	ttl := time.Duration(notice.SecondsLeft) * time.Second
	if !waiting.Closes.IsZero() {
		ttl = min(ttl, time.Until(waiting.Closes))
	}
	return time.Time{}, w.send(ctx, notice, owed, waiting.message(ttl))
}

// owed is the person's devices that were not told the notice yet.
func (w sweeper) owed(ctx context.Context, notice sqlc.ClaimPushNoticeRow) ([]Device, error) {
	devices, err := w.Devices(ctx, notice.IdentityID.String())
	return slices.DeleteFunc(devices, func(d Device) bool {
		return slices.ContainsFunc(notice.Told, func(told pgtype.UUID) bool { return told.String() == d.ID })
	}), err
}

// send tells the devices a notice, all at once so that one that hangs does not hold the others.
func (w sweeper) send(ctx context.Context, notice sqlc.ClaimPushNoticeRow, owed []Device, message Message) error {
	// A push service counts whole seconds.
	if message.TTL < time.Second {
		return nil
	}
	failed := make([]error, len(owed))
	var sends sync.WaitGroup
	for i, device := range owed {
		sends.Go(func() {
			failed[i] = safely(func() error { return w.tellDevice(ctx, notice, device, message) })
		})
	}
	sends.Wait()
	return errors.Join(failed...)
}

func (w sweeper) tellDevice(ctx context.Context, notice sqlc.ClaimPushNoticeRow, device Device, m Message) error {
	started := time.Now()
	failure := w.Send(ctx, device, m)
	if failure == nil {
		// Written first, so that a restart while another device hangs does not tell this one again.
		w.markTold(ctx, notice, device)
	}
	return w.keepAnswer(ctx, notice.IdentityID, device, started, failure)
}

func (w sweeper) markTold(ctx context.Context, notice sqlc.ClaimPushNoticeRow, device Device) {
	ctx, cancel := afterwards(ctx)
	defer cancel()
	id, err := parseUUID(device.ID)
	if err == nil {
		err = sqlc.New(w.pool).MarkPushNoticeTold(ctx, sqlc.MarkPushNoticeToldParams{ID: notice.ID, DeviceID: id})
	}
	if err != nil {
		// Not a failed send: trying again would tell the device twice for certain.
		slog.Warn("push: a told device was not kept", "notice", notice.ID.String(), "err", err)
	}
}

func (w Waiting) message(ttl time.Duration) Message {
	m := Message{
		Title: "Aura ha una domanda per te", Path: "/c/" + w.ConversationID, Tag: "waiting-" + w.ConversationID,
		Urgent: true, TTL: ttl,
	}
	switch w.Kind {
	case WaitingApproval:
		m.Title, m.Body = "Aura aspetta la tua conferma", w.Title
	case WaitingDraft:
		m.Title = "Una bozza da rivedere"
	}
	return m
}

// afterwards is the context of a write that keeps what already happened: Aura stopping does not
// cancel it.
func afterwards(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), settleBudget)
}

// safely turns a panic of step into its error. It names the panic's type and place, never its
// value, which can hold what step was handling.
func safely(step func() error) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("push: panic %T\n%s", value, debug.Stack())
		}
	}()
	return step()
}
