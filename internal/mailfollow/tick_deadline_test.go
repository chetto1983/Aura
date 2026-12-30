package mailfollow

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// due is an open row whose deadline passed an hour ago, on a working day at noon.
func due(id int64, account, thread, subject string) Follow {
	row := watched(id, account, thread, subject)
	row.Deadline = tickNow.Add(-time.Hour)
	return row
}

func expired(id int64, account, thread, subject string) Follow {
	row := due(id, account, thread, subject)
	row.State = StateExpired
	return row
}

func inRome(t *testing.T, w *Watch) *time.Location {
	t.Helper()
	loc := rome(t)
	w.Zone = func(context.Context, string) *time.Location { return loc }
	return loc
}

func sentByMe(mail *fakeGofer, thread string, at time.Time) {
	mail.put("a1", "sent", mailRow("s-"+thread, thread, "Me", "me@example.com", at))
}

func TestTickTellsAPassedDeadline(t *testing.T) {
	w, store, _ := world(watched(7, "a1", "t-1", "[aura-misura] attesa 2"))
	loc := inRome(t, w)
	store.rows[0].AnchorAt = time.Date(2025, 12, 22, 23, 30, 0, 0, time.UTC)
	store.rows[0].Deadline = time.Date(2025, 12, 26, 17, 0, 0, 0, loc)
	w.Now = func() time.Time { return time.Date(2025, 12, 29, 12, 0, 0, 0, loc) }
	out := tick(t, w)
	// Sent at half past midnight where the person is.
	told := "Ada Rossi non ha ancora risposto alla tua mail «[aura-misura] attesa 2» del 23 dicembre.\nVuoi che prepari un sollecito?"
	if out.Notice != told || out.Record != told {
		t.Fatalf("notice %q, record %q", out.Notice, out.Record)
	}
	want := []Button{
		{Text: "Prepara il sollecito", Data: AnswerData(7, ActionPrepare)},
		{Text: "Ricordamelo tra 3 giorni", Data: AnswerData(7, ActionLater)},
		{Text: "Non serve più", Data: AnswerData(7, ActionDrop)},
	}
	if !slices.Equal(out.Buttons, want) || store.rows[0].State != StateExpired ||
		out.Summary != "open=1 answered=0 removed=0 expired=1 unread=none" {
		t.Fatalf("buttons %+v, row %+v, summary %q", out.Buttons, store.rows[0], out.Summary)
	}
	if again := tick(t, w); again.Notice != "" || again.Buttons != nil || again.Told != nil {
		t.Fatalf("told twice: %+v", again)
	}
}

func TestTickWaitsForWorkingHours(t *testing.T) {
	loc := rome(t)
	at := func(month time.Month, day, hour, minute, second int) time.Time {
		return time.Date(2026, month, day, hour, minute, second, 0, loc)
	}
	utc := func(hour, minute int) time.Time { return time.Date(2026, 10, 26, hour, minute, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		deadline, now time.Time
		told          bool
	}{
		"Saturday":                  {at(12, 19, 12, 0, 0), at(12, 19, 13, 0, 0), false},
		"Sunday":                    {at(12, 19, 12, 0, 0), at(12, 20, 12, 0, 0), false},
		"Monday before nine":        {at(12, 19, 12, 0, 0), at(12, 21, 8, 59, 59), false},
		"Monday at nine":            {at(12, 19, 12, 0, 0), at(12, 21, 9, 0, 0), true},
		"Friday evening":            {at(12, 18, 19, 30, 0), at(12, 18, 19, 31, 0), false},
		"the last second":           {at(12, 22, 10, 0, 0), at(12, 22, 18, 59, 59), true},
		"at seven":                  {at(12, 22, 10, 0, 0), at(12, 22, 19, 0, 0), false},
		"the deadline is now":       {at(12, 22, 10, 0, 0), at(12, 22, 10, 0, 0), true},
		"a second early":            {at(12, 22, 10, 0, 0), at(12, 22, 9, 59, 59), false},
		"after summer time, before": {at(10, 24, 12, 0, 0), utc(7, 59), false},
		"after summer time, at":     {at(10, 24, 12, 0, 0), utc(8, 0), true},
		// An account that was down past the deadline is not told at night.
		"long past, on a Saturday": {at(12, 15, 12, 0, 0), at(12, 19, 12, 0, 0), false},
	} {
		row := watched(1, "a1", "t-1", "")
		row.Deadline, row.LineAt, row.ChangedAt = c.deadline, c.now.Add(-time.Hour), c.now.Add(-time.Hour)
		w, store, _ := world(row)
		inRome(t, w)
		w.Now = func() time.Time { return c.now }
		out := tick(t, w)
		if told := out.Notice != ""; told != c.told || (store.rows[0].State == StateExpired) != c.told {
			t.Errorf("%s: notice %q, state %s", name, out.Notice, store.rows[0].State)
		}
		if c.told && !strings.HasPrefix(out.Notice, "Ada Rossi non ha ancora risposto alla tua mail (senza oggetto) del ") {
			t.Errorf("%s: notice %q", name, out.Notice)
		}
	}
}

func TestTickDoesNotExpireAnUnreadableAccount(t *testing.T) {
	for name, spoil := range map[string]func(*fakeGofer){
		"accounts fail":   func(m *fakeGofer) { m.fail["list_accounts"] = errors.New("502") },
		"identities fail": func(m *fakeGofer) { m.fail["list_identities"] = errors.New("502") },
		"the read fails":  func(m *fakeGofer) { m.fail["search_messages/a1"] = errors.New("502") },
		"Sent fails": func(m *fakeGofer) {
			replyFrom(m, "a1", "t-1", "Ada", tickNow.Add(-time.Minute))
			m.fail["search_messages/a1/sent"] = errors.New("502")
		},
		"folders fail": func(m *fakeGofer) {
			sentByMe(m, "t-1", tickNow.Add(-time.Minute))
			m.fail["list_folders/a1"] = errors.New("502")
		},
		"a sync_error":     func(m *fakeGofer) { m.accounts[0]["sync_error"] = "invalid grant" },
		"the account left": func(m *fakeGofer) { m.accounts = m.accounts[1:] },
	} {
		w, store, mail := world(due(1, "a1", "t-1", "s"), expired(2, "a1", "t-2", "s"))
		spoil(mail)
		out, _ := w.Tick(context.Background(), tickOwner)
		if out.Notice != "" || store.rows[0].State != StateOpen || store.rows[1].State != StateExpired {
			t.Errorf("%s: %+v, rows %+v", name, out, store.rows)
		}
	}
}

// The person follows the conversation again while the sweep reads: the old deadline expires nothing.
func TestTickExpiresOnlyTheDeadlineItJudged(t *testing.T) {
	w, store, _ := world(due(1, "a1", "t-1", "s"))
	store.beforeSwap = func() { store.rows[0].Deadline = tickNow.Add(48 * time.Hour) }
	if out := tick(t, w); out.Notice != "" || out.Buttons != nil || store.rows[0].State != StateOpen {
		t.Fatalf("%+v, row %+v", out, store.rows[0])
	}
}

// A deadline and a reply in the same tick: the reply wins.
func TestReplyNoticeOffersContinue(t *testing.T) {
	w, _, mail := world(due(4, "a1", "t-1", "s"))
	replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-time.Minute))
	out := tick(t, w)
	want := []Button{{Text: "Continua a seguirla", Data: AnswerData(4, ActionContinue)}}
	if out.Notice != "Ada ha risposto alla tua mail «s»." || !slices.Equal(out.Buttons, want) {
		t.Fatalf("%+v", out)
	}
}

func TestTickNumbersTheButtonsOfSeveralFollowUps(t *testing.T) {
	w, _, mail := world(watched(3, "a1", "t-1", "uno"), due(9, "a1", "t-2", "due"))
	replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-time.Minute))
	out := tick(t, w)
	if !strings.HasPrefix(out.Notice, "1. Ada ha risposto alla tua mail «uno».\n\n2. Ada Rossi non ha ancora risposto alla tua mail «due» ") {
		t.Fatalf("notice %q", out.Notice)
	}
	want := []Button{
		{Text: "1 · Continua a seguirla", Data: AnswerData(3, ActionContinue)},
		{Text: "2 · Prepara il sollecito", Data: AnswerData(9, ActionPrepare)},
		{Text: "2 · Ricordamelo tra 3 giorni", Data: AnswerData(9, ActionLater)},
		{Text: "2 · Non serve più", Data: AnswerData(9, ActionDrop)},
	}
	if !slices.Equal(out.Buttons, want) {
		t.Fatalf("buttons %+v", out.Buttons)
	}
}

func TestTickTellsAReplyAfterTheDeadline(t *testing.T) {
	w, store, mail := world(expired(1, "a1", "t-1", "s"))
	replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-time.Minute))
	// The person's own reminder in the same read: the reply wins.
	sentByMe(mail, "t-1", tickNow.Add(-30*time.Second))
	out := tick(t, w)
	if out.Notice != "Ada ha risposto alla tua mail «s»." || store.rows[0].State != StateAnswered ||
		out.Summary != "open=0 answered=1 removed=0 unread=none" {
		t.Fatalf("%+v, row %+v", out, store.rows[0])
	}
	if !store.rows[0].LineAt.Equal(tickNow.Add(-time.Minute)) {
		t.Fatalf("line %s", store.rows[0].LineAt)
	}
}

func TestTickReopensAfterOwnReminder(t *testing.T) {
	row := expired(1, "a1", "t-1", "s")
	w, store, mail := world(row)
	loc := inRome(t, w)
	at := tickNow.Add(-time.Minute)
	sentByMe(mail, "t-1", at)
	out := tick(t, w)
	got := store.rows[0]
	if out.Notice != "" || out.Buttons != nil || got.State != StateOpen || !got.LineAt.Equal(row.LineAt) ||
		!got.Deadline.Equal(AddWorkdays(at, 3, loc)) {
		t.Fatalf("%+v, row %+v", out, got)
	}
}

// A draft with a second copy is not told by its folder: only Sent says a reminder went out, and the
// anchor sitting there vouches for nothing newer.
func TestTickIgnoresADraftOfTheReminder(t *testing.T) {
	row := expired(1, "a1", "t-1", "s")
	w, store, mail := world(row)
	sentByMe(mail, "t-1", row.LineAt)
	mail.put("a1", "archive", mailRow("d", "t-1", "Me", "me@example.com", tickNow.Add(-time.Minute)))
	if out := tick(t, w); out.Notice != "" || store.rows[0].State != StateExpired {
		t.Fatalf("%+v, row %+v", out, store.rows[0])
	}
	if mail.count("search_messages a1/sent") != 1 {
		t.Fatalf("calls %v", mail.calls)
	}
}

// A reminder written by hand before the deadline must not reopen the row after its notice.
func TestTickExpiresPastAReminderSentBeforeTheDeadline(t *testing.T) {
	row := due(1, "a1", "t-1", "s")
	w, store, mail := world(row)
	sentByMe(mail, "t-1", tickNow.Add(-90*time.Minute))
	if out := tick(t, w); out.Notice == "" || !store.rows[0].LineAt.Equal(row.LineAt) {
		t.Fatalf("%+v, row %+v", out, store.rows[0])
	}
	if tick(t, w); store.rows[0].State != StateExpired {
		t.Fatalf("row %+v", store.rows[0])
	}
}

func TestTickTellsAnUndeliveredMail(t *testing.T) {
	at := tickNow.Add(-time.Hour)
	open := map[State]string{StateOpen: "1", StateExpired: "0"}
	for _, sender := range []string{
		"MAILER-DAEMON@googlemail.com", "Postmaster@example.net", "MicrosoftExchange329e71ec88ae4615@example.net",
	} {
		for _, row := range []Follow{watched(5, "a1", "t-1", "s"), expired(5, "a1", "t-1", "s")} {
			w, store, mail := world(row)
			mail.put("a1", "inbox", mailRow("2", "t-1", "Ada Rossi", sender, at))
			out := tick(t, w)
			want := []Button{{Text: "Continua a seguirla", Data: AnswerData(5, ActionContinue)}}
			summary := "open=" + open[row.State] + " answered=0 removed=0 undelivered=1 unread=none"
			if out.Notice != "La tua mail «s» a Ada Rossi non risulta consegnata." || !slices.Equal(out.Buttons, want) || out.Summary != summary ||
				store.rows[0].State != StateUndelivered || !store.rows[0].LineAt.Equal(at) {
				t.Errorf("%s from %s: %+v, row %+v", sender, row.State, out, store.rows[0])
			}
		}
	}
}

// Only the address's local part says a message is a report, never the name shown with it.
func TestTickTakesThePersonsMessageOverAReport(t *testing.T) {
	older, newer := tickNow.Add(-time.Hour), tickNow.Add(-time.Minute)
	for name, times := range map[string][2]time.Time{"report last": {older, newer}, "report first": {newer, older}} {
		w, store, mail := world(watched(1, "a1", "t-1", "s"))
		mail.put("a1", "inbox",
			mailRow("2", "t-1", "Mail Delivery Subsystem", "ada@mailer-daemon.example", times[0]),
			mailRow("3", "t-1", "Ada", "mailer-daemon@example.net", times[1]),
		)
		if got := tick(t, w).Notice; got != "Mail Delivery Subsystem ha risposto alla tua mail «s»." {
			t.Errorf("%s: notice %q", name, got)
		}
		// Continued, the report already read is not news.
		store.rows[0].State = StateOpen
		if got := tick(t, w).Notice; got != "" {
			t.Errorf("%s: then told %q", name, got)
		}
	}
}

func TestTickIgnoresAReportOlderThanTheLine(t *testing.T) {
	row := watched(1, "a1", "t-1", "s")
	w, store, mail := world(row)
	mail.put("a1", "inbox", mailRow("2", "t-1", "x", "postmaster@example.net", row.LineAt))
	if out := tick(t, w); out.Notice != "" || store.rows[0].State != StateOpen {
		t.Fatalf("%+v", out)
	}
}

func TestTickMovesTheLineOfAnExpiredRow(t *testing.T) {
	row := expired(1, "a1", "t-1", "s")
	row.LineAt = tickNow.Add(-17 * day)
	w, store, _ := world(row)
	tick(t, w)
	if got := store.rows[0]; got.State != StateExpired || !got.LineAt.Equal(tickNow.Add(-Lookback)) {
		t.Fatalf("row %+v", got)
	}
}

func undelivered(id int64) Follow {
	row := due(id, "a1", "t-1", "s")
	row.State = StateUndelivered
	return row
}

func reportFrom(mail *fakeGofer, id string, at time.Time) {
	mail.put("a1", "inbox", mailRow(id, "t-1", "x", "postmaster@example.net", at))
}

// The same senders report a delay the server is still retrying: the mail can arrive and be answered.
func TestTickTellsAReplyThatFollowsAReport(t *testing.T) {
	w, store, mail := world(watched(1, "a1", "t-1", "s"))
	reportFrom(mail, "2", tickNow.Add(-time.Hour))
	tick(t, w)
	replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-time.Minute))
	out := tick(t, w)
	if out.Notice != "Ada ha risposto alla tua mail «s»." || store.rows[0].State != StateAnswered {
		t.Fatalf("%+v, row %+v", out, store.rows[0])
	}
}

func TestTickSaysNothingOfASecondReport(t *testing.T) {
	row := undelivered(1)
	w, store, mail := world(row)
	at := tickNow.Add(-time.Minute)
	reportFrom(mail, "3", at)
	out := tick(t, w)
	got := store.rows[0]
	if out.Notice != "" || out.Buttons != nil || got.State != StateUndelivered || !got.LineAt.Equal(at) ||
		!got.ChangedAt.Equal(row.ChangedAt) {
		t.Fatalf("%+v, row %+v", out, got)
	}
}

func TestTickReopensAnUndeliveredMailSentAgain(t *testing.T) {
	older, newer := tickNow.Add(-time.Hour), tickNow.Add(-time.Minute)
	for name, c := range map[string]struct {
		report, own time.Time
		to          State
	}{
		"sent again after the report": {older, newer, StateOpen},
		"the report of what was sent": {newer, older, StateUndelivered},
		"sent again, no report":       {time.Time{}, newer, StateOpen},
	} {
		w, store, mail := world(undelivered(1))
		if !c.report.IsZero() {
			reportFrom(mail, "3", c.report)
		}
		sentByMe(mail, "t-1", c.own)
		out := tick(t, w)
		got := store.rows[0]
		if out.Notice != "" || got.State != c.to {
			t.Errorf("%s: %+v, row %+v", name, out, got)
		}
		if c.to == StateOpen && !got.Deadline.Equal(AddWorkdays(c.own, 3, time.UTC)) {
			t.Errorf("%s: deadline %s", name, got.Deadline)
		}
	}
}

func TestTickMovesTheLineOfAnUndeliveredRow(t *testing.T) {
	row := undelivered(1)
	row.LineAt = tickNow.Add(-17 * day)
	w, store, _ := world(row)
	tick(t, w)
	if got := store.rows[0]; got.State != StateUndelivered || !got.LineAt.Equal(tickNow.Add(-Lookback)) {
		t.Fatalf("row %+v", got)
	}
}

// The deadline is Friday evening and the person writes again on Saturday, before Monday's notice.
func TestTickTakesAReminderSentBeforeTheNoticeAsANewDeadline(t *testing.T) {
	loc := rome(t)
	deadline := time.Date(2026, 12, 18, 20, 0, 0, 0, loc)
	saturday := time.Date(2026, 12, 19, 11, 0, 0, 0, loc)
	row := watched(1, "a1", "t-1", "s")
	row.Deadline, row.LineAt, row.ChangedAt = deadline, deadline.Add(-day), deadline.Add(-day)
	for name, c := range map[string]struct {
		own, now time.Time
		state    State
		deadline time.Time
	}{
		"after the deadline, before the notice": {saturday, saturday.Add(time.Hour), StateOpen, AddWorkdays(saturday, 3, loc)},
		"after the deadline, at notice time": {
			saturday, time.Date(2026, 12, 21, 9, 0, 0, 0, loc), StateOpen, AddWorkdays(saturday, 3, loc),
		},
		"before the deadline": {deadline.Add(-time.Hour), time.Date(2026, 12, 21, 9, 0, 0, 0, loc), StateExpired, deadline},
		"at the deadline":     {deadline, time.Date(2026, 12, 21, 9, 0, 0, 0, loc), StateExpired, deadline},
	} {
		w, store, mail := world(row)
		inRome(t, w)
		w.Now = func() time.Time { return c.now }
		sentByMe(mail, "t-1", c.own)
		out := tick(t, w)
		got := store.rows[0]
		if (out.Notice != "") != (c.state == StateExpired) || got.State != c.state || !got.Deadline.Equal(c.deadline) ||
			!got.LineAt.Equal(row.LineAt) {
			t.Errorf("%s: %+v, row %+v", name, out, got)
		}
		if c.state == StateOpen && !got.ChangedAt.Equal(row.ChangedAt) {
			t.Errorf("%s: the state did not change: %s", name, got.ChangedAt)
		}
	}
}

func TestTickPostponesOnlyTheDeadlineItJudged(t *testing.T) {
	w, store, mail := world(due(1, "a1", "t-1", "s"))
	sentByMe(mail, "t-1", tickNow.Add(-time.Minute))
	moved := tickNow.Add(48 * time.Hour)
	store.beforeSwap = func() { store.rows[0].Deadline = moved }
	if out := tick(t, w); out.Notice != "" || !store.rows[0].Deadline.Equal(moved) || store.rows[0].State != StateOpen {
		t.Fatalf("%+v, row %+v", out, store.rows[0])
	}
}

// A reply in the same read as the late reminder still wins.
func TestTickTellsAReplyOverALateReminder(t *testing.T) {
	w, store, mail := world(due(1, "a1", "t-1", "s"))
	replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-2*time.Minute))
	sentByMe(mail, "t-1", tickNow.Add(-time.Minute))
	if got := tick(t, w).Notice; got != "Ada ha risposto alla tua mail «s»." || store.rows[0].State != StateAnswered {
		t.Fatalf("notice %q, row %+v", got, store.rows[0])
	}
}

// A conversation followed before the hidden characters were dropped at the read still holds them.
func TestTickTellsAnOldRowWithoutItsHiddenCharacters(t *testing.T) {
	for subject, want := range map[string]string{"\u202eRicambi": "«Ricambi»", "\u202e": "(senza oggetto)"} {
		row := watched(1, "a1", "t-1", subject)
		row.Counterpart, row.Deadline = "\u2066Ada Rossi", tickNow.Add(-time.Minute)
		w, _, _ := world(row)
		if got := tick(t, w).Notice; !strings.HasPrefix(got, "Ada Rossi non ha ancora risposto alla tua mail "+want+" del ") {
			t.Errorf("notice %q", got)
		}
	}
}
