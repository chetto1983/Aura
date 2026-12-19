package cron

// quiet_hours.go is a person's "Non disturbare" (operator, 2026-12-18): the minutes of the day,
// on the task's zone's wall clock, when a notice that is neither destructive nor immediate waits
// for the window's end (D-23). Each person sets their own in Impostazioni; a person with none is
// never quiet. The window is read at every notice, never snapshotted at boot, and a window that
// cannot be read delivers now: a notice is never lost to quiet hours.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

// ErrQuietWindowInvalid refuses anything but two different "HH:MM" times.
var ErrQuietWindowInvalid = errors.New("quiet hours: a window is two different HH:MM times")

// quietHoursReadTimeout bounds the row read: the predicates carry no context, and a database that
// hangs must deliver the notice rather than stall the run's completion.
const quietHoursReadTimeout = 3 * time.Second

// QuietWindow is a person's quiet hours as minutes of the day, [Start, End). Start after End wraps
// midnight; Start equal to End is no window, and ParseQuietWindow refuses it.
type QuietWindow struct{ Start, End int }

// ParseQuietWindow reads two times written as exactly two digits, a colon and two digits, the
// shape StartText and EndText give back.
func ParseQuietWindow(start, end string) (QuietWindow, error) {
	s, okS := parseHHMM(start)
	e, okE := parseHHMM(end)
	if !okS || !okE || s == e {
		return QuietWindow{}, ErrQuietWindowInvalid
	}
	return QuietWindow{Start: s, End: e}, nil
}

func parseHHMM(text string) (int, bool) {
	if len(text) != 5 || text[2] != ':' || !isDigit(text[0]) || !isDigit(text[1]) || !isDigit(text[3]) || !isDigit(text[4]) {
		return 0, false
	}
	h, m := int(text[0]-'0')*10+int(text[1]-'0'), int(text[3]-'0')*10+int(text[4]-'0')
	if h > 23 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// StartText is the window's start as "HH:MM", the shape ParseQuietWindow reads.
func (w QuietWindow) StartText() string { return hhmm(w.Start) }

// EndText is the window's end as "HH:MM".
func (w QuietWindow) EndText() string { return hhmm(w.End) }

func hhmm(minute int) string { return fmt.Sprintf("%02d:%02d", minute/60, minute%60) }

// endAround returns the instant the window holding now ends; false when now is outside it. now is
// read on its own location's wall clock, and the end is built on that clock, so a day the clocks
// jump still ends at the person's HH:MM.
func (w QuietWindow) endAround(now time.Time) (time.Time, bool) {
	minute := now.Hour()*60 + now.Minute()
	endOn := func(days int) time.Time {
		y, mo, d := now.Date()
		return time.Date(y, mo, d+days, w.End/60, w.End%60, 0, 0, now.Location())
	}
	switch {
	case w.Start < w.End && minute >= w.Start && minute < w.End:
		return endOn(0), true
	case w.Start > w.End && minute >= w.Start:
		return endOn(1), true
	case w.Start > w.End && minute < w.End:
		return endOn(0), true
	}
	return time.Time{}, false
}

// endIn returns the instant the window holding now ends on tz's wall clock, in UTC; false when now
// is outside it. An unknown zone reads as UTC, as the scheduler's own clock does.
func (w QuietWindow) endIn(tz string, now time.Time) (time.Time, bool) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	end, ok := w.endAround(now.In(loc))
	return end.UTC(), ok
}

// QuietWindowReader reads a person's window; ok=false when they set none.
type QuietWindowReader interface {
	QuietWindow(ctx context.Context, identityID string) (QuietWindow, bool, error)
}

// QuietHours answers the dispatcher's QuietHoursEnd from the person's own row. Now defaults to
// time.Now.
type QuietHours struct {
	Reader QuietWindowReader
	Now    func() time.Time
}

// End returns the instant the person's current window ends. A task with no person (a system
// sweep's sentinel) has no window and reads nothing; an unknown zone reads as UTC, as the
// scheduler's own clock does.
func (q QuietHours) End(identityID, tz string) (time.Time, bool) {
	if _, err := uuid.Parse(identityID); err != nil {
		return time.Time{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), quietHoursReadTimeout)
	defer cancel()
	window, ok, err := q.Reader.QuietWindow(ctx, identityID)
	if err != nil {
		slog.Warn("quiet hours unread: the notice goes out now", "identity", identityID, "err", err)
		return time.Time{}, false
	}
	if !ok {
		return time.Time{}, false
	}
	now := time.Now
	if q.Now != nil {
		now = q.Now
	}
	return window.endIn(tz, now())
}
