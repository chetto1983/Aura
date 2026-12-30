package mailfollow

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
)

const day = 24 * time.Hour

// Ten rows close in a tick: the rest stay open with their lines, and the next tick tells them.
func TestTickTellsTenATickAndTheRestNext(t *testing.T) {
	var rows []Follow
	for i := range 11 {
		rows = append(rows, watched(int64(i+1), "a1", fmt.Sprintf("t-%d", i), "s"))
	}
	rows[10].LineAt = tickNow.Add(-20 * day)
	w, store, mail := world(rows...)
	for i := range 11 {
		replyFrom(mail, "a1", fmt.Sprintf("t-%d", i), "Ada", tickNow.Add(-time.Hour))
	}
	out := tick(t, w)
	lines := strings.Split(out.Notice, "\n\n")
	if len(lines) != noticeItems || lines[9] != "10. Ada ha risposto alla tua mail «s»." || out.Summary != "open=11 answered=10 removed=0 unread=none" {
		t.Fatalf("lines %q, summary %q", lines, out.Summary)
	}
	if last := store.rows[10]; last.State != StateOpen || !last.LineAt.Equal(tickNow.Add(-20*day)) {
		t.Fatalf("the eleventh %+v", last)
	}
	if got := tick(t, w).Notice; got != "Ada ha risposto alla tua mail «s»." || store.rows[10].State != StateAnswered {
		t.Fatalf("second tick %q, %+v", got, store.rows[10])
	}
}

func TestTickCountsDroppedRowsInTheTen(t *testing.T) {
	var rows []Follow
	for i := range 12 {
		row := watched(int64(i+1), []string{"a1", "gone"}[i/6], fmt.Sprintf("t-%d", i), "s")
		if row.Account == "gone" {
			row.FailingSince = tickNow.Add(-2 * time.Hour)
		}
		rows = append(rows, row)
	}
	w, _, mail := world(rows...)
	for i := range 6 {
		replyFrom(mail, "a1", fmt.Sprintf("t-%d", i), "Ada", tickNow.Add(-time.Hour))
	}
	out := tick(t, w)
	if strings.Count(out.Notice, "\n\n") != noticeItems-1 || out.Summary != "open=12 answered=6 removed=4 unread=none" {
		t.Fatalf("notice %q, summary %q", out.Notice, out.Summary)
	}
	if got := tick(t, w).Summary; got != "open=2 answered=0 removed=2 unread=none" {
		t.Fatalf("second tick %q", got)
	}
}

func TestTickMovesTheLineOfAWatchedRow(t *testing.T) {
	behind, near, unread := watched(1, "a1", "t-1", "s"), watched(2, "a1", "t-2", "s"), watched(3, "a2", "t-3", "s")
	behind.LineAt, near.LineAt, unread.LineAt = tickNow.Add(-16*day-time.Hour), tickNow.Add(-15*day), tickNow.Add(-20*day)
	w, store, mail := world(behind, near, unread)
	mail.fail["search_messages/a2"] = errors.New("down")
	tick(t, w)
	if got := store.rows[0]; !got.LineAt.Equal(tickNow.Add(-14*day)) || !got.ChangedAt.Equal(behind.ChangedAt) {
		t.Fatalf("behind %+v", got)
	}
	if !store.rows[1].LineAt.Equal(near.LineAt) || !store.rows[2].LineAt.Equal(unread.LineAt) {
		t.Fatalf("moved %+v", store.rows[1:])
	}
}

// Gofer may hand over a reply days late, with its old date: a quiet read does not move the line past it.
func TestTickTellsAReplyGoferSyncsDaysLate(t *testing.T) {
	row := watched(1, "a1", "t-1", "s")
	row.LineAt = tickNow.Add(-5 * day)
	w, _, mail := world(row)
	if got := tick(t, w).Notice; got != "" {
		t.Fatalf("notice %q", got)
	}
	replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-3*day))
	if got := tick(t, w).Notice; got != "Ada ha risposto alla tua mail «s»." {
		t.Fatalf("notice %q", got)
	}
}

// Gofer's unified folders answer empty for an account switched off in its view settings.
func TestTickTellsAReplyInASwitchedOffAccount(t *testing.T) {
	w, _, mail := world(watched(1, "a1", "t-1", "s"))
	mail.off["a1"] = true
	replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-time.Hour))
	if got := tick(t, w).Notice; got != "Ada ha risposto alla tua mail «s»." {
		t.Fatalf("notice %q", got)
	}
}

func TestTickTellsAReplyFiledInArchive(t *testing.T) {
	w, _, mail := world(watched(1, "a1", "t-1", "s"))
	mail.put("a1", "archive", mailRow("2", "t-1", "Ada", "ada@example.net", tickNow.Add(-time.Hour)))
	if got := tick(t, w).Notice; got != "Ada ha risposto alla tua mail «s»." {
		t.Fatalf("notice %q", got)
	}
}

func TestTickReadsOnlyTheAccountWhenQuiet(t *testing.T) {
	w, _, mail := world(watched(1, "a1", "t-1", "s"), watched(2, "a2", "t-2", "s"))
	tick(t, w)
	want := []string{"list_accounts", "list_identities", "search_messages a1", "search_messages a2"}
	if !slices.Equal(mail.calls, want) {
		t.Fatalf("calls %v", mail.calls)
	}
}

// An account with no Sent folder is never searched with no folder, which Gofer reads as every one;
// with no Drafts folder nothing is left out.
func TestTickTellsAReplyOnAnAccountWithoutSentOrDrafts(t *testing.T) {
	w, _, mail := world(watched(1, "a1", "t-1", "s"))
	mail.noFolder["a1/sent"], mail.noFolder["a1/drafts"] = true, true
	replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-time.Hour))
	if got := tick(t, w).Notice; got != "Ada ha risposto alla tua mail «s»." {
		t.Fatalf("notice %q", got)
	}
	if mail.count("search_messages") != 0 || mail.count("search_messages a1") != 1 {
		t.Fatalf("calls %v", mail.calls)
	}
}

// failing counts the follow-ups whose account's clock runs.
func failing(store *memoryFollows) (n int) {
	for _, f := range store.rows {
		if !f.FailingSince.IsZero() {
			n++
		}
	}
	return n
}

func TestTickDropsFollowUpsOfAnAccountMissingForAnHour(t *testing.T) {
	for name, left := range map[string]int{"another account is left": 1, "the list is empty": 0} {
		expired := watched(3, "a1", "t-3", "scaduta")
		expired.State = StateExpired
		w, store, mail := world(watched(1, "a1", "t-1", "uno"), expired)
		if left == 0 {
			mail.accounts, mail.identities = []map[string]any{}, nil
		} else {
			mail.accounts = mail.accounts[1:]
		}
		now := tickNow
		w.Now = func() time.Time { return now }
		for _, at := range []time.Duration{0, 59 * time.Minute} {
			now = tickNow.Add(at)
			if out := tick(t, w); out.Notice != "" || store.rows[0].State != StateOpen || !store.rows[0].FailingSince.Equal(tickNow) {
				t.Fatalf("%s at %s: %+v, %+v", name, at, out, store.rows[0])
			}
		}
		now = tickNow.Add(61 * time.Minute)
		if got := tick(t, w).Notice; got != removed || store.rows[0].State != StateDropped || store.rows[1].State != StateExpired {
			t.Fatalf("%s: notice %q, rows %+v", name, got, store.rows)
		}
		if got := tick(t, w).Notice; got != "" {
			t.Fatalf("%s: told twice: %q", name, got)
		}
	}
}

func TestTickClearsTheClockOfAnAccountThatComesBack(t *testing.T) {
	w, store, mail := world(watched(1, "a1", "t-1", "uno"), watched(2, "a2", "t-2", "due"))
	now := tickNow
	w.Now = func() time.Time { return now }
	all := mail.accounts
	mail.accounts = []map[string]any{}
	tick(t, w)
	if failing(store) != 2 {
		t.Fatalf("rows %+v", store.rows)
	}
	now, mail.accounts = tickNow.Add(30*time.Minute), all
	if out := tick(t, w); out.Notice != "" || failing(store) != 0 {
		t.Fatalf("%+v, rows %+v", out, store.rows)
	}
	// Missing again, it gets a new hour.
	now, mail.accounts = tickNow.Add(2*time.Hour), []map[string]any{}
	if out := tick(t, w); out.Notice != "" || store.rows[0].State != StateOpen {
		t.Fatalf("%+v, rows %+v", out, store.rows)
	}
}

// One clock serves an unreadable account and a missing one.
func TestTickDropsAtOnceAnAccountThatFailedForAnHourAndThenWentMissing(t *testing.T) {
	w, _, mail := world(failingSince(2 * time.Hour))
	mail.accounts = mail.accounts[1:]
	if got := tick(t, w).Notice; got != removed {
		t.Fatalf("notice %q", got)
	}
}

func TestTickLogsWhyAnAccountWasNotRead(t *testing.T) {
	defer func(d time.Duration) { accountReadTimeout = d }(accountReadTimeout)
	accountReadTimeout = 20 * time.Millisecond
	defer func(l *slog.Logger) { slog.SetDefault(l) }(slog.Default())
	for class, spoil := range map[string]func(*fakeGofer){
		"call failed":    func(m *fakeGofer) { m.fail["search_messages/a1"] = errors.New("502 for ada@example.net") },
		"timeout":        func(m *fakeGofer) { m.hang = "a1" },
		"not syncing":    func(m *fakeGofer) { m.accounts[0]["sync_error"] = "invalid grant for me@example.com" },
		"too many pages": func(m *fakeGofer) { m.endless = "a1" },
	} {
		var log bytes.Buffer
		slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
		w, _, mail := world(watched(1, "a1", "t-1", "Offerta"))
		spoil(mail)
		tick(t, w)
		_, got, warned := strings.Cut(log.String(), "level=WARN ")
		if !warned || !strings.Contains(strings.ReplaceAll(got, `"`, ""), "class="+class+" ") || !strings.Contains(got, "provider=gmail") {
			t.Errorf("%s: log %q", class, log.String())
		}
		for _, secret := range []string{"@", "Offerta", "502", "invalid grant", "a1"} {
			if strings.Contains(got, secret) {
				t.Errorf("%s: the log carries %q: %q", class, secret, got)
			}
		}
	}
}
