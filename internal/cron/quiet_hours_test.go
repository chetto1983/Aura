package cron

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	personA = "0b5e8c4e-6a43-4f43-9a4c-6f7f1d1c0a01"
	personB = "0b5e8c4e-6a43-4f43-9a4c-6f7f1d1c0a02"
)

// windowsOf keeps each person's window, or fails every read; a save records the zone it was
// given.
type windowsOf struct {
	windows map[string]QuietWindow
	err     error
	reads   []string
	savedIn *time.Location
}

func (f *windowsOf) QuietWindow(_ context.Context, identityID string) (QuietWindow, bool, error) {
	f.reads = append(f.reads, identityID)
	if f.err != nil {
		return QuietWindow{}, false, f.err
	}
	w, ok := f.windows[identityID]
	return w, ok, nil
}

func (f *windowsOf) SetQuietWindow(_ context.Context, identityID string, w *QuietWindow, loc *time.Location) error {
	f.windows[identityID], f.savedIn = *w, loc
	return nil
}

func mustWindow(t *testing.T, start, end string) QuietWindow {
	t.Helper()
	w, err := ParseQuietWindow(start, end)
	if err != nil {
		t.Fatalf("ParseQuietWindow(%q, %q): %v", start, end, err)
	}
	return w
}

func quietAt(store QuietWindowStore, at time.Time) QuietHours {
	return QuietHours{Store: store, Now: func() time.Time { return at }}
}

func quietNow(q QuietHours, identityID string) bool {
	_, ok := q.End(context.Background(), identityID)
	return ok
}

func zoneOf(loc *time.Location) func(context.Context, string) *time.Location {
	return func(context.Context, string) *time.Location { return loc }
}

// alwaysQuiet holds every notice it is asked about until now: due at the next sweep.
func alwaysQuiet(context.Context, string) (time.Time, bool) { return time.Now().UTC(), true }

func TestQuietWindowWrapsMidnight(t *testing.T) {
	t.Parallel()
	night := &windowsOf{windows: map[string]QuietWindow{personA: mustWindow(t, "22:00", "07:00")}}
	day := &windowsOf{windows: map[string]QuietWindow{personA: mustWindow(t, "09:00", "17:00")}}
	at := func(h, m int) time.Time { return time.Date(2026, 6, 4, h, m, 0, 0, time.UTC) }
	cases := []struct {
		name   string
		reader *windowsOf
		at     time.Time
		end    time.Time
	}{
		{"late evening waits for tomorrow morning", night, at(23, 30), time.Date(2026, 6, 5, 7, 0, 0, 0, time.UTC)},
		{"the window opens at its start", night, at(22, 0), time.Date(2026, 6, 5, 7, 0, 0, 0, time.UTC)},
		{"early morning waits for this morning", night, at(6, 59), at(7, 0)},
		{"the window is over at its end", night, at(7, 0), time.Time{}},
		{"midday is not quiet", night, at(12, 0), time.Time{}},
		{"a daytime window", day, at(12, 0), at(17, 0)},
		{"before a daytime window", day, at(8, 59), time.Time{}},
		{"a daytime window is over at its end", day, at(17, 0), time.Time{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := quietAt(c.reader, c.at)
			end, ok := q.End(context.Background(), personA)
			if ok != !c.end.IsZero() || !end.Equal(c.end) {
				t.Fatalf("End at %s = %s, %v; want %s", c.at.Format("15:04"), end, ok, c.end)
			}
		})
	}
}

// The window is the person's wall clock in their Profile's zone, on the days the clock jumps too.
func TestQuietWindowFollowsThePersonsZoneAcrossDST(t *testing.T) {
	t.Parallel()
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	night := &windowsOf{windows: map[string]QuietWindow{personA: mustWindow(t, "22:00", "07:00")}}
	cases := []struct {
		name string
		at   time.Time
		end  time.Time
	}{
		// 2027-03-28 the clocks go forward at 02:00: 07:00 CEST is 05:00 UTC.
		{"spring forward", time.Date(2027, 3, 27, 23, 0, 0, 0, rome), time.Date(2027, 3, 28, 5, 0, 0, 0, time.UTC)},
		// 2026-10-25 the clocks go back at 03:00: 07:00 CET is 06:00 UTC.
		{"fall back", time.Date(2026, 10, 24, 23, 0, 0, 0, rome), time.Date(2026, 10, 25, 6, 0, 0, 0, time.UTC)},
		// 21:30 UTC is 23:30 in Rome in summer: quiet there, not in UTC.
		{"the person's zone, not UTC", time.Date(2026, 7, 1, 21, 30, 0, 0, time.UTC), time.Date(2026, 7, 2, 5, 0, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			quiet := quietAt(night, c.at)
			quiet.Zone = zoneOf(rome)
			end, ok := quiet.End(context.Background(), personA)
			if !ok || !end.Equal(c.end) {
				t.Fatalf("End = %s, %v; want %s", end.UTC(), ok, c.end)
			}
		})
	}
}

// The window is read on the person's Profile zone, never on the zone of the task that sent the
// notice (operator's ruling): a task scheduled on New York's clock still waits for Rome's
// morning, and saving the window moves held notices on the same zone.
func TestQuietHoursAreOnThePersonsZoneNotTheTasks(t *testing.T) {
	t.Parallel()
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	reader := &windowsOf{windows: map[string]QuietWindow{personA: mustWindow(t, "22:00", "07:00")}}
	// 21:30 UTC is 23:30 in Rome, quiet there, and 17:30 in New York, not quiet there.
	quiet := quietAt(reader, time.Date(2026, 7, 1, 21, 30, 0, 0, time.UTC))
	quiet.Zone = zoneOf(rome)
	channel := &buttonChannel{}
	task := sweepTask(RouteTelegram, 7)
	task.IdentityID, task.TZ = personA, "America/New_York"
	store := dispatchOffer(t, offering(), DispatchDeps{ChannelDeliverer: channel, ButtonDeliverer: channel,
		QuietHoursEnd: quiet.End}, task)
	if want := time.Date(2026, 7, 2, 5, 0, 0, 0, time.UTC); len(store.inserted) != 1 || !store.inserted[0].NotifyAfter.Equal(want) || len(channel.calls) != 0 {
		t.Fatalf("rows %+v, pushes %v; want one held until %s", store.inserted, channel.calls, want)
	}
	if err := quiet.SetQuietWindow(context.Background(), personA, &QuietWindow{Start: 60, End: 120}); err != nil || reader.savedIn != rome {
		t.Fatalf("saved in %v, %v; want Rome", reader.savedIn, err)
	}
}

func TestQuietWindowRefusesWhatIsNotAWindow(t *testing.T) {
	t.Parallel()
	for _, c := range [][2]string{
		{"22:00", "22:00"}, {"24:00", "07:00"}, {"25:00", "07:00"}, {"7", "08:00"}, {"", "07:00"},
		{"22:00", ""}, {"7:00", "08:00"}, {"22:60", "07:00"}, {" 22:00", "07:00"}, {"+2:00", "07:00"},
		{"22:00:00", "07:00"}, {"２２:00", "07:00"}, {"-1:00", "07:00"},
	} {
		if w, err := ParseQuietWindow(c[0], c[1]); !errors.Is(err, ErrQuietWindowInvalid) {
			t.Errorf("ParseQuietWindow(%q, %q) = %+v, %v; want ErrQuietWindowInvalid", c[0], c[1], w, err)
		}
	}
	w := mustWindow(t, "00:00", "23:59")
	if w.StartText() != "00:00" || w.EndText() != "23:59" {
		t.Fatalf("round trip = %q-%q", w.StartText(), w.EndText())
	}
}

// One person's window defers that person's notice and nobody else's, and the deferred notice
// keeps its buttons and the window's end.
func TestQuietHoursAreThePersonsOwn(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 6, 4, 23, 30, 0, 0, time.UTC)
	reader := &windowsOf{windows: map[string]QuietWindow{personA: mustWindow(t, "22:00", "07:00")}}
	quiet := quietAt(reader, at)
	for _, c := range []struct {
		person   string
		deferred bool
	}{{personA, true}, {personB, false}} {
		channel := &buttonChannel{}
		deps := DispatchDeps{ChannelDeliverer: channel, ButtonDeliverer: channel,
			QuietHoursEnd: quiet.End}
		task := sweepTask(RouteTelegram, 7)
		task.IdentityID, task.TZ = c.person, "UTC"
		store := dispatchOffer(t, offering(), deps, task)
		if !c.deferred {
			if len(store.inserted) != 0 || !slices.Equal(channel.calls, []string{"buttons 7"}) {
				t.Fatalf("%s: rows %+v, pushes %v; want the notice now", c.person, store.inserted, channel.calls)
			}
			continue
		}
		if len(channel.calls) != 0 || len(store.inserted) != 1 {
			t.Fatalf("%s: pushes %v, rows %+v; want one deferred row", c.person, channel.calls, store.inserted)
		}
		row := store.inserted[0]
		if want := time.Date(2026, 6, 5, 7, 0, 0, 0, time.UTC); row.Status != "pending" || !row.NotifyAfter.Equal(want) ||
			!slices.Equal(row.Buttons, noticeButtons) {
			t.Fatalf("deferred row %+v; want pending until %s with the buttons", row, want)
		}
	}
}

// A window that cannot be read delivers the notice now and says so in the log: a notice is never
// lost to quiet hours.
func TestQuietHoursReadFailureDelivers(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	quiet := quietAt(&windowsOf{err: errors.New("connection refused")}, time.Date(2026, 6, 4, 23, 30, 0, 0, time.UTC))
	channel := &buttonChannel{}
	task := sweepTask(RouteTelegram, 7)
	task.IdentityID = personA
	store := dispatchOffer(t, offering(), DispatchDeps{ChannelDeliverer: channel, ButtonDeliverer: channel,
		QuietHoursEnd: quiet.End}, task)
	if len(store.inserted) != 0 || !slices.Equal(channel.calls, []string{"buttons 7"}) {
		t.Fatalf("rows %+v, pushes %v; want the notice now", store.inserted, channel.calls)
	}
	if log := buf.String(); !strings.Contains(log, "quiet hours") || !strings.Contains(log, "connection refused") {
		t.Fatalf("log %q does not say the window was unread", log)
	}
}

// The window is read at every notice: one set, changed or turned off in Impostazioni holds from the
// next notice, with no restart.
func TestQuietHoursAreReadAtEveryNotice(t *testing.T) {
	t.Parallel()
	reader := &windowsOf{windows: map[string]QuietWindow{}}
	quiet := quietAt(reader, time.Date(2026, 6, 4, 23, 30, 0, 0, time.UTC))
	if quietNow(quiet, personA) {
		t.Fatal("quiet before any window was set")
	}
	reader.windows[personA] = mustWindow(t, "22:00", "07:00")
	if !quietNow(quiet, personA) {
		t.Fatal("a window set is not seen at the next notice")
	}
	delete(reader.windows, personA)
	if quietNow(quiet, personA) || len(reader.reads) != 3 {
		t.Fatalf("turned off, still quiet; reads %v", reader.reads)
	}
}

// A task with no person (a system sweep's sentinel) has no window, and nothing is read for it.
func TestQuietHoursOfNoPersonAreNone(t *testing.T) {
	t.Parallel()
	reader := &windowsOf{windows: map[string]QuietWindow{}}
	quiet := quietAt(reader, time.Date(2026, 6, 4, 23, 30, 0, 0, time.UTC))
	for _, id := range []string{"", "local"} {
		if quietNow(quiet, id) {
			t.Fatalf("%q is quiet", id)
		}
	}
	if len(reader.reads) != 0 {
		t.Fatalf("read %v for no person", reader.reads)
	}
}

// The sweep delivers a deferred notice when its stored end comes, with no second look at the
// window: saving the window is what moves a held notice (SetQuietWindow re-stamps it), so the
// sweep only reads the stamp.
func TestTheSweepDeliversAtTheStoredEnd(t *testing.T) {
	t.Parallel()
	channel := &buttonChannel{}
	row := PendingNotification{ID: "n-1", NotifyRoute: string(RouteTelegram), Body: "«Perché»: ha scritto Bob.",
		IdentityID: personA, TelegramUserID: 7, Buttons: noticeButtons}
	sweep := &fakeNotificationStore{sweepRows: []PendingNotification{row}}
	reader := &windowsOf{windows: map[string]QuietWindow{personA: mustWindow(t, "00:00", "23:59")}}
	quiet := quietAt(reader, time.Date(2026, 6, 4, 12, 0, 0, 0, time.UTC))
	d := NewDispatch(nil, DispatchDeps{Store: sweep, NotificationStore: sweep, Notifier: &captureNotifier{},
		ChannelDeliverer: channel, ButtonDeliverer: channel, QuietHoursEnd: quiet.End})
	if err := d.sweepNotifications(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if !slices.Equal(channel.calls, []string{"buttons 7"}) || !slices.Equal(sweep.delivered, []string{"n-1"}) || len(reader.reads) != 0 {
		t.Fatalf("pushes %v, delivered %v, reads %v; want the row out with no read", channel.calls, sweep.delivered, reader.reads)
	}
}
