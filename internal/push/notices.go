package push

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"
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
	// sweepMax bounds one sweep.
	sweepMax = 100
	// noticeBudget bounds one notice, and settleBudget the writes after it: together they stay
	// under the minute ClaimPushNotice takes it for.
	noticeBudget = 30 * time.Second
	settleBudget = 5 * time.Second
)

// sweeper tells people's devices what waits for them.
type sweeper struct {
	*Store
	read     WaitingReader
	quietEnd func(ctx context.Context, identityID string) (time.Time, bool)
}

// NewSweeper is the worker that tells people's devices what waits for them. quietEnd is the end of
// the person's "Non disturbare" when it is on now.
func (s *Store) NewSweeper(read WaitingReader, quietEnd func(context.Context, string) (time.Time, bool)) *conversations.Sweeper {
	w := sweeper{Store: s, read: read, quietEnd: quietEnd}
	return conversations.NewSweeper(conversations.SweeperConfig{Interval: sweepInterval, Sweep: w.sweep})
}

func (w sweeper) sweep(ctx context.Context) {
	q := sqlc.New(w.pool)
	if err := q.DeleteExpiredPushNotices(ctx); err != nil {
		slog.Warn("push: the notices could not be read", "err", err)
		return
	}
	for range sweepMax {
		notice, err := q.ClaimPushNotice(ctx)
		if errors.Is(err, pgx.ErrNoRows) || ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Warn("push: the notices could not be read", "err", err)
			return
		}
		w.settle(ctx, notice)
	}
}

// settle tells a claimed notice and writes what became of it: done, held by the quiet hours, or to
// be tried again.
func (w sweeper) settle(ctx context.Context, notice sqlc.ClaimPushNoticeRow) {
	var until time.Time
	var quiet bool
	err := safely(func() error {
		ctx, cancel := context.WithTimeout(ctx, noticeBudget)
		defer cancel()
		if until, quiet = w.quietEnd(ctx, notice.IdentityID.String()); quiet {
			return nil
		}
		return w.tell(ctx, notice)
	})
	ctx, cancel := afterwards(ctx)
	defer cancel()
	q := sqlc.New(w.pool)
	switch {
	case err != nil:
		slog.Warn("push: a notice will be tried again", "notice", notice.ID.String(), "err", err)
		err = q.RetryPushNotice(ctx, notice.ID)
	case quiet:
		err = q.HoldPushNotice(ctx, sqlc.HoldPushNoticeParams{
			ID: notice.ID, QuietUntil: pgtype.Timestamptz{Time: until, Valid: true},
		})
	default:
		err = q.DeletePushNotice(ctx, notice.ID)
	}
	if err != nil {
		slog.Warn("push: what became of a notice was not kept", "notice", notice.ID.String(), "err", err)
	}
}

// tell sends a notice to the devices still owed it, all at once so that one that hangs does not
// hold the others. The pause is read last, with nothing left to do but send.
func (w sweeper) tell(ctx context.Context, notice sqlc.ClaimPushNoticeRow) error {
	person := notice.IdentityID.String()
	devices, err := w.Devices(ctx, person)
	if err != nil {
		return err
	}
	owed := slices.DeleteFunc(devices, func(d Device) bool {
		return slices.ContainsFunc(notice.Told, func(told pgtype.UUID) bool { return told.String() == d.ID })
	})
	if len(owed) == 0 {
		return nil
	}
	waiting, err := w.read.Waiting(ctx, person, notice.Ref.String())
	if err != nil || !waiting.Open {
		return err
	}
	ttl := time.Duration(notice.SecondsLeft) * time.Second
	if !waiting.Closes.IsZero() {
		ttl = min(ttl, time.Until(waiting.Closes))
	}
	// A push service counts whole seconds.
	if ttl < time.Second {
		return nil
	}
	message := waiting.message(ttl)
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
	err := w.Send(ctx, device, m)
	if errors.Is(err, ErrGone) {
		slog.Info("push: a device is removed", "notice", notice.ID.String(), "err", err)
		return w.forget(ctx, notice.IdentityID, device)
	}
	if err != nil {
		return err
	}
	// Written at once, so that a restart while another device hangs does not tell this one again.
	id, err := parseUUID(device.ID)
	if err != nil {
		return err
	}
	ctx, cancel := afterwards(ctx)
	defer cancel()
	err = sqlc.New(w.pool).MarkPushNoticeTold(ctx, sqlc.MarkPushNoticeToldParams{ID: notice.ID, DeviceID: id})
	if err != nil {
		// Not a failed send: trying again would tell the device twice for certain.
		slog.Warn("push: a told device was not kept", "notice", notice.ID.String(), "err", err)
	}
	return nil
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
