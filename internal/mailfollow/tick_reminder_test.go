package mailfollow

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// The reply is dated before the reminder and Gofer hands it over after: the reminder's date must not
// hide it.
func TestTickTellsAReplyThatCrossedTheReminder(t *testing.T) {
	w, store, mail := world(expired(1, "a1", "t-1", "s"))
	sentByMe(mail, "t-1", tickNow.Add(-40*time.Minute))
	if out := tick(t, w); out.Notice != "" || store.rows[0].State != StateOpen {
		t.Fatalf("%+v, row %+v", out, store.rows[0])
	}
	replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-50*time.Minute))
	if got := tick(t, w).Notice; got != "Ada ha risposto alla tua mail «s»." || store.rows[0].State != StateAnswered {
		t.Fatalf("notice %q, row %+v", got, store.rows[0])
	}
}

// Whatever their dates and whichever the sweep meets first, the reply is told, and once.
func TestTickTellsAReplyAndAReminderInAnyOrder(t *testing.T) {
	early, late := tickNow.Add(-50*time.Minute), tickNow.Add(-10*time.Minute)
	for name, dates := range map[string]struct{ reply, reminder time.Time }{
		"the reply is older": {early, late}, "the reminder is older": {late, early}, "the same second": {late, late},
	} {
		for _, row := range []Follow{expired(1, "a1", "t-1", "s"), due(1, "a1", "t-1", "s"), watched(1, "a1", "t-1", "s")} {
			for order, first := range map[string][2]bool{
				"in one read": {true, true}, "the reply first": {true, false}, "the reminder first": {false, true},
			} {
				w, store, mail := world(row)
				told := ""
				for i := range 3 {
					if first[0] == (i == 0) && i < 2 {
						replyFrom(mail, "a1", "t-1", "Ada", dates.reply)
					}
					if first[1] == (i == 0) && i < 2 {
						sentByMe(mail, "t-1", dates.reminder)
					}
					told += tick(t, w).Notice
				}
				if told != "Ada ha risposto alla tua mail «s»." || store.rows[0].State != StateAnswered {
					t.Errorf("%s, %s, from %s: told %q, row %+v", name, order, row.State, told, store.rows[0])
				}
			}
		}
	}
}

// The reminder stays past the line for as long as nobody answers: it reopens the row once, and only a
// later one reopens it again.
func TestTickReopensOnceForEachReminder(t *testing.T) {
	w, store, mail := world(expired(1, "a1", "t-1", "s"))
	now := tickNow
	w.Now = func() time.Time { return now }
	for i := range 2 {
		sent := now.Add(-time.Minute)
		mail.put("a1", "sent", mailRow(fmt.Sprintf("s-%d", i), "t-1", "Me", "me@example.com", sent))
		tick(t, w)
		deadline := AddWorkdays(sent, DefaultWorkdays, time.UTC)
		if got := store.rows[0]; got.State != StateOpen || !got.Deadline.Equal(deadline) {
			t.Fatalf("reminder %d: row %+v", i, got)
		}
		now = deadline.Add(time.Hour)
		if out := tick(t, w); out.Notice == "" || store.rows[0].State != StateExpired {
			t.Fatalf("reminder %d: %+v, row %+v", i, out, store.rows[0])
		}
		for range 2 {
			if out := tick(t, w); out.Notice != "" || store.rows[0].State != StateExpired {
				t.Fatalf("reminder %d reopened it twice: %+v, row %+v", i, out, store.rows[0])
			}
		}
		now = now.Add(time.Hour)
	}
}

// Gofer may hand over late a reminder that left before the deadline: it is older than the notice.
func TestTickKeepsAnExpiredRowForAReminderSentBeforeItsDeadline(t *testing.T) {
	for name, before := range map[string]time.Duration{"before": time.Minute, "at": 0} {
		row := expired(1, "a1", "t-1", "s")
		w, store, mail := world(row)
		sentByMe(mail, "t-1", row.Deadline.Add(-before))
		if out := tick(t, w); out.Notice != "" || store.rows[0].State != StateExpired {
			t.Errorf("%s the deadline: %+v, row %+v", name, out, store.rows[0])
		}
	}
}

// "Ricordamelo" and "Continua" on a row whose reminder is still past the line.
func TestTickKeepsTheDeadlineAButtonSet(t *testing.T) {
	sent := tickNow.Add(-90 * time.Minute)
	for a, row := range map[Action]Follow{ActionLater: expired(1, "a1", "t-1", "s"), ActionContinue: undelivered(1)} {
		w, store, mail := world(row)
		sentByMe(mail, "t-1", sent)
		f, err := answer(context.Background(), store, tickOwner, 1, a, tickNow, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		if out := tick(t, w); out.Notice != "" || store.rows[0].State != StateOpen || !store.rows[0].Deadline.Equal(f.Deadline) {
			t.Errorf("%c: %+v, row %+v", a, out, store.rows[0])
		}
	}
}

// The mail came back and the person has already sent it again: the report is told, and the resend
// opens the row, whose report is not news any more.
func TestTickEndsOpenAfterAReportAndANewerResendInOneRead(t *testing.T) {
	report, resend := tickNow.Add(-30*time.Minute), tickNow.Add(-20*time.Minute)
	for _, row := range []Follow{
		watched(1, "a1", "t-1", "s"), due(1, "a1", "t-1", "s"), expired(1, "a1", "t-1", "s"), undelivered(1),
	} {
		w, store, mail := world(row)
		reportFrom(mail, "2", report)
		sentByMe(mail, "t-1", resend)
		told := ""
		for range 4 {
			told += tick(t, w).Notice
		}
		want := "La tua mail «s» a Ada Rossi non risulta consegnata."
		if row.State == StateUndelivered {
			want = ""
		}
		got := store.rows[0]
		if told != want || got.State != StateOpen || !got.LineAt.Equal(report) ||
			!got.Deadline.Equal(AddWorkdays(resend, DefaultWorkdays, time.UTC)) {
			t.Errorf("from %s: told %q, row %+v", row.State, told, got)
		}
	}
}

// A long wait moves the line under the reminder and past nothing that was not read.
func TestTickMovesAFarLineWithAReminderPastIt(t *testing.T) {
	row := expired(1, "a1", "t-1", "s")
	row.LineAt, row.Deadline = tickNow.Add(-17*day), tickNow.Add(-15*day)
	w, store, mail := world(row)
	sentByMe(mail, "t-1", tickNow.Add(-16*day))
	tick(t, w)
	if got := store.rows[0]; got.State != StateExpired || !got.LineAt.Equal(tickNow.Add(-Lookback)) {
		t.Fatalf("row %+v", got)
	}
}
