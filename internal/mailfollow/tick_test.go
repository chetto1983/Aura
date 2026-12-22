package mailfollow

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const tickOwner = "11111111-1111-4111-8111-111111111111"

var tickNow = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func watched(id int64, account, thread, subject string) Follow {
	return Follow{
		ID: id, Account: account, ThreadID: thread, Subject: subject, Counterpart: "Ada Rossi", State: StateOpen,
		LineAt: tickNow.Add(-2 * time.Hour), ChangedAt: tickNow.Add(-2 * time.Hour),
	}
}

func longClosed() Follow {
	old := watched(9, "a1", "t-9", "vecchia")
	old.State, old.ChangedAt = StateDropped, tickNow.Add(-31*24*time.Hour)
	return old
}

func world(rows ...Follow) (*Watch, *memoryFollows, *fakeGofer) {
	store, mail := &memoryFollows{rows: rows, fail: map[string]error{}}, newGofer()
	return &Watch{Store: store, Mail: mail, Now: func() time.Time { return tickNow }}, store, mail
}

func tick(t *testing.T, w *Watch) Outcome {
	t.Helper()
	out, err := w.Tick(context.Background(), tickOwner)
	if err != nil {
		t.Fatalf("tick: %v", err)
	}
	return out
}

func replyFrom(mail *fakeGofer, account, thread, name string, at time.Time) {
	mail.all[account] = append(mail.all[account], mailRow("r-"+thread, thread, name, "ada@example.net", at))
}

func TestTickTellsAReply(t *testing.T) {
	w, store, mail := world(watched(1, "a1", "t-1", "[aura-misura] attesa 1"))
	at := tickNow.Add(-time.Hour)
	mail.all["a1"] = []map[string]any{
		mailRow("2", "t-1", "Old", "old@example.net", at.Add(-time.Minute)),
		mailRow("3", "t-1", "Ada Rossi", "ada@example.net", at),
	}
	out := tick(t, w)
	if out.Notice != "«[aura-misura] attesa 1»: ha scritto Ada Rossi." {
		t.Fatalf("notice %q", out.Notice)
	}
	if got := store.rows[0]; got.State != StateAnswered || !got.LineAt.Equal(at) {
		t.Fatalf("row %+v", got)
	}
	if out.Summary != "open=1 answered=1 removed=0 unread=none" {
		t.Fatalf("summary %q", out.Summary)
	}
	// Nothing is in memory: the next run, a restart included, has nothing left to tell.
	if again := tick(t, &Watch{Store: store, Mail: mail, Now: w.Now}); again.Notice != "" {
		t.Fatalf("second tick %+v", again)
	}
}

// A reply that sits in the inbox and in an archive is two rows and one line.
func TestTickTellsOnceAReplyFoundInTwoFolders(t *testing.T) {
	w, _, mail := world(watched(1, "a1", "t-1", "s"))
	at := tickNow.Add(-time.Hour)
	mail.all["a1"] = []map[string]any{
		mailRow("2", "t-1", "Ada", "ada@example.net", at), mailRow("7", "t-1", "Ada", "ada@example.net", at),
	}
	if got := tick(t, w).Notice; got != "«s»: ha scritto Ada." {
		t.Fatalf("notice %q", got)
	}
}

func TestTickNamesTheAddressWithoutANameAndASubjectlessMail(t *testing.T) {
	w, _, mail := world(watched(1, "a1", "t-1", ""))
	mail.all["a1"] = []map[string]any{mailRow("2", "t-1", "", "ADA@example.net", tickNow.Add(-time.Hour))}
	if got := tick(t, w).Notice; got != "«(senza oggetto)»: ha scritto ada@example.net." {
		t.Fatalf("notice %q", got)
	}
}

func TestTickKeepsTheNoticeOneBoundedLine(t *testing.T) {
	w, _, mail := world(watched(1, "a1", "t-1", "«s»"))
	replyFrom(mail, "a1", "t-1", "Ada\r\n2. «x»: ha scritto Boss.\x00"+strings.Repeat("a", 900), tickNow.Add(-time.Hour))
	got := tick(t, w).Notice
	if strings.ContainsAny(got, "\r\n\x00") || len([]rune(got)) > maxTextRunes+40 {
		t.Fatalf("notice %q", got)
	}
}

func TestTickIgnoresOwnMessagesWhileOpen(t *testing.T) {
	w, store, mail := world(watched(1, "a1", "t-1", "s"))
	// The person's other account, in cc to themselves.
	mail.all["a1"] = []map[string]any{mailRow("2", "t-1", "Me", "me@example.org", tickNow.Add(-time.Hour))}
	if out := tick(t, w); out.Notice != "" || store.rows[0].State != StateOpen {
		t.Fatalf("told %q, %+v", out.Notice, store.rows[0])
	}
	if mail.count("list_messages a1 sent") != 0 {
		t.Fatalf("an own message is no candidate: %v", mail.calls)
	}
}

func TestTickTakesAnAliasFromSentAsTheirOwn(t *testing.T) {
	w, store, mail := world(watched(1, "a1", "t-1", "s"))
	at := tickNow.Add(-time.Hour)
	// The send-as alias is in no identity: the Sent row and its inbox copy are both their own.
	mail.all["a1"] = []map[string]any{mailRow("2", "t-1", "Me", "alias@example.com", at), mailRow("9", "t-1", "Me", "alias@example.com", at)}
	mail.sent["a1"] = []map[string]any{mailRow("2", "t-1", "Me", "alias@example.com", at)}
	if out := tick(t, w); out.Notice != "" || store.rows[0].State != StateOpen {
		t.Fatalf("told %q, %+v", out.Notice, store.rows[0])
	}
}

func TestTickIgnoresMessagesOfOtherThreads(t *testing.T) {
	w, store, mail := world(watched(1, "a1", "t-1", "s"))
	replyFrom(mail, "a1", "t-2", "Ada", tickNow.Add(-time.Hour))
	replyFrom(mail, "a2", "t-1", "Ada", tickNow.Add(-time.Hour))
	if out := tick(t, w); out.Notice != "" || store.rows[0].State != StateOpen {
		t.Fatalf("told %q", out.Notice)
	}
}

func TestTickIgnoresMessagesAtOrBeforeLine(t *testing.T) {
	row := watched(1, "a1", "t-1", "s")
	w, store, mail := world(row)
	replyFrom(mail, "a1", "t-1", "Ada", row.LineAt)
	replyFrom(mail, "a1", "t-1", "Ada", row.LineAt.Add(-time.Second))
	mail.all["a1"] = append(mail.all["a1"], map[string]any{
		"id": "8", "thread_id": "t-1", "date": "yesterday", "from": address("Ada", "ada@example.net"),
	})
	out := tick(t, w)
	if out.Notice != "" || store.rows[0].State != StateOpen || !strings.HasSuffix(out.Summary, "unread=none") {
		t.Fatalf("told %+v", out)
	}
}

func TestTickJoinsSeveralRepliesInOneNotice(t *testing.T) {
	w, _, mail := world(watched(1, "a1", "t-1", "uno"), watched(2, "a2", "t-2", "due"))
	replyFrom(mail, "a1", "t-1", "Ada Rossi", tickNow.Add(-time.Hour))
	replyFrom(mail, "a2", "t-2", "Bob", tickNow.Add(-time.Hour))
	want := "1. «uno»: ha scritto Ada Rossi.\n2. «due»: ha scritto Bob."
	if got := tick(t, w).Notice; got != want {
		t.Fatalf("notice %q", got)
	}
}

func TestTickCountsTheLinesPastTheTenth(t *testing.T) {
	var rows []Follow
	for i := range 12 {
		rows = append(rows, watched(int64(i+1), "a1", fmt.Sprintf("t-%d", i), "s"))
	}
	w, _, mail := world(rows...)
	for i := range 12 {
		replyFrom(mail, "a1", fmt.Sprintf("t-%d", i), "Ada", tickNow.Add(-time.Hour))
	}
	lines := strings.Split(tick(t, w).Notice, "\n")
	if len(lines) != noticeItems+1 || lines[noticeItems] != "e altre 2" {
		t.Fatalf("lines %q", lines)
	}
	if mail.count("list_messages a1 all") != 1 {
		t.Fatalf("an account is read once: %v", mail.calls)
	}
}

func TestTickReadsSentOnlyForACandidate(t *testing.T) {
	w, _, mail := world(watched(1, "a1", "t-1", "s"), watched(2, "a2", "t-2", "s"))
	replyFrom(mail, "a2", "t-2", "Ada", tickNow.Add(-time.Hour))
	replyFrom(mail, "a1", "other", "Ada", tickNow.Add(-time.Hour))
	tick(t, w)
	if mail.count("list_messages a1 sent") != 0 || mail.count("list_messages a2 sent") != 1 || mail.count("list_accounts") != 1 {
		t.Fatalf("calls %v", mail.calls)
	}
}

func TestTickDoesNothingWithNoOpenRow(t *testing.T) {
	closed := watched(1, "a1", "t-1", "s")
	closed.State = StateExpired
	w, store, mail := world(closed)
	store.fail["prune"] = errors.New("nothing is old enough to prune")
	if out := tick(t, w); out.Notice != "" || len(mail.calls) != 0 || store.lists != 1 || store.writes != 0 {
		t.Fatalf("out %+v, calls %v", out, mail.calls)
	}
}

const outage = "Non riesco a leggere la posta di Gmail: le mail seguite lì restano in attesa."

func failingSince(since time.Duration) Follow {
	row := watched(1, "a1", "t-1", "uno")
	row.FailingSince = tickNow.Add(-since)
	return row
}

func TestTickKeepsFollowUpsOfAnUnreadableAccount(t *testing.T) {
	for name, spoil := range map[string]func(*fakeGofer){
		"the read fails": func(m *fakeGofer) { m.fail["list_messages/a1"] = errors.New("502 for ada@example.net") },
		"Sent fails":     func(m *fakeGofer) { m.fail["list_messages/a1/sent"] = errors.New("502") },
		"a sync_error":   func(m *fakeGofer) { m.accounts[0]["sync_error"] = "invalid grant for me@example.com" },
		"mail sync off":  func(m *fakeGofer) { m.accounts[0]["mail_sync"] = false },
	} {
		w, store, mail := world(failingSince(2*time.Hour), watched(2, "a2", "t-2", "due"))
		replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-time.Hour))
		replyFrom(mail, "a2", "t-2", "Bob", tickNow.Add(-time.Hour))
		spoil(mail)
		out := tick(t, w)
		if out.Notice != "«due»: ha scritto Bob.\n\n"+outage {
			t.Errorf("%s: notice %q", name, out.Notice)
		}
		if store.rows[0].State != StateOpen || out.Summary != "open=2 answered=1 removed=0 unread=Gmail" {
			t.Errorf("%s: row %+v, summary %q", name, store.rows[0], out.Summary)
		}
	}
}

func TestTickCutsAnAccountThatHangs(t *testing.T) {
	defer func(d time.Duration) { accountReadTimeout = d }(accountReadTimeout)
	accountReadTimeout = 20 * time.Millisecond
	w, store, mail := world(watched(1, "a1", "t-1", "uno"), watched(2, "a2", "t-2", "due"))
	mail.hang = "a1"
	replyFrom(mail, "a2", "t-2", "Bob", tickNow.Add(-time.Hour))
	if got := tick(t, w).Notice; got != "«due»: ha scritto Bob." {
		t.Fatalf("notice %q", got)
	}
	if !store.rows[0].FailingSince.Equal(tickNow) {
		t.Fatalf("row %+v", store.rows[0])
	}
}

// A run that ends is not the account's failure: no outage clock starts.
func TestTickStartsNoOutageWhenTheRunEnds(t *testing.T) {
	w, store, mail := world(watched(1, "a1", "t-1", "uno"))
	mail.hang = "a1"
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := w.Tick(ctx, tickOwner); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
	if !store.rows[0].FailingSince.IsZero() {
		t.Fatalf("row %+v", store.rows[0])
	}
}

func TestTickTellsAnOutageAfterAnHourAndOnceADay(t *testing.T) {
	w, store, mail := world(watched(1, "a1", "t-1", "uno"))
	now := tickNow
	w.Now = func() time.Time { return now }
	for _, step := range []struct {
		at   time.Duration
		want string
		down bool
	}{
		{0, "", true}, {59 * time.Minute, "", true}, {61 * time.Minute, outage, true}, {62 * time.Minute, "", true},
		// It ends and starts again the same day: a new hour, and still once a day.
		{2 * time.Hour, "", false}, {3 * time.Hour, "", true}, {5 * time.Hour, "", true},
		{26 * time.Hour, outage, true}, {27 * time.Hour, "", true},
	} {
		now = tickNow.Add(step.at)
		delete(mail.fail, "list_messages/a1")
		if step.down {
			mail.fail["list_messages/a1"] = errors.New("down")
		}
		if got := tick(t, w).Notice; got != step.want {
			t.Fatalf("at %s: %q, want %q", step.at, got, step.want)
		}
		if !step.down && !store.rows[0].FailingSince.IsZero() {
			t.Fatalf("at %s: a good read keeps %+v", step.at, store.rows[0])
		}
	}
}

// A conversation followed during an outage does not have it told again the same day.
func TestTickTellsAnOutageOncePerAccount(t *testing.T) {
	old := failingSince(3 * time.Hour)
	old.FailureNotice = tickNow.Add(-time.Hour)
	w, _, mail := world(old, watched(2, "a1", "t-2", "nuova"))
	mail.fail["list_messages/a1"] = errors.New("down")
	if got := tick(t, w).Notice; got != "" {
		t.Fatalf("notice %q", got)
	}
}

func TestTickMovesTheLineOfAWatchedRow(t *testing.T) {
	behind, near, unread := watched(1, "a1", "t-1", "s"), watched(2, "a1", "t-2", "s"), watched(3, "a2", "t-3", "s")
	behind.LineAt, near.LineAt, unread.LineAt = tickNow.Add(-73*time.Hour), tickNow.Add(-71*time.Hour), tickNow.Add(-73*time.Hour)
	w, store, mail := world(behind, near, unread)
	mail.fail["list_messages/a2"] = errors.New("down")
	tick(t, w)
	if got := store.rows[0]; !got.LineAt.Equal(tickNow.Add(-48*time.Hour)) || !got.ChangedAt.Equal(behind.ChangedAt) {
		t.Fatalf("behind %+v", got)
	}
	if !store.rows[1].LineAt.Equal(near.LineAt) || !store.rows[2].LineAt.Equal(unread.LineAt) {
		t.Fatalf("moved %+v", store.rows[1:])
	}
}

func TestTickTellsNothingWhenStopWinsTheSwap(t *testing.T) {
	w, store, mail := world(watched(1, "a1", "t-1", "s"))
	replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-time.Hour))
	store.beforeSwap = func() { store.rows[0].State = StateDropped }
	if out := tick(t, w); out.Notice != "" || store.rows[0].State != StateDropped {
		t.Fatalf("told %q, %+v", out.Notice, store.rows[0])
	}
}

func TestTickTwiceAtOnceTellsOnce(t *testing.T) {
	w, _, mail := world(failingSince(2*time.Hour), watched(3, "a2", "t-9", "risposta"))
	mail.accounts[0]["sync_error"] = "down"
	replyFrom(mail, "a2", "t-9", "Ada", tickNow.Add(-time.Hour))
	notices := make(chan string, 2)
	for range 2 {
		go func() {
			out, err := w.Tick(context.Background(), tickOwner)
			if err != nil {
				out.Notice = err.Error()
			}
			notices <- out.Notice
		}()
	}
	both := <-notices + "\n" + <-notices
	if strings.Count(both, "ha scritto") != 1 || strings.Count(both, "Non riesco") != 1 {
		t.Fatalf("told %q", both)
	}
}

// A run that fails is not pushed, so with something to tell it must end well.
func TestTickTellsWhatItMovedBeforeAnError(t *testing.T) {
	for _, method := range []string{"transition/2", "move", "mark", "claim", "prune"} {
		behind := watched(3, "a1", "t-3", "ferma")
		behind.LineAt = tickNow.Add(-73 * time.Hour)
		down := failingSince(2 * time.Hour)
		down.ID, down.Account = 4, "a2"
		w, store, mail := world(watched(1, "a1", "t-1", "uno"), watched(2, "a1", "t-2", "due"), behind, down, longClosed())
		replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-time.Hour))
		replyFrom(mail, "a1", "t-2", "Bob", tickNow.Add(-time.Hour))
		mail.fail["list_messages/a2"] = errors.New("down")
		store.fail[method] = errors.New("the database went away")
		out, err := w.Tick(context.Background(), tickOwner)
		if err != nil || !strings.Contains(out.Notice, "«uno»: ha scritto Ada.") {
			t.Errorf("%s: %+v, %v", method, out, err)
		}
		if !strings.HasSuffix(out.Summary, " failed=store") {
			t.Errorf("%s: summary %q", method, out.Summary)
		}
	}
}

func TestTickFailsWhenTheStoreDoesAndNothingIsToTell(t *testing.T) {
	broken := errors.New("the database went away")
	for method, row := range map[string]Follow{"list": watched(1, "a1", "t-1", "s"), "prune": longClosed()} {
		w, store, _ := world(row)
		store.fail[method] = broken
		if _, err := w.Tick(context.Background(), tickOwner); !errors.Is(err, broken) {
			t.Errorf("%s: %v", method, err)
		}
	}
}

func TestTickChangesNothingWhenAccountsCannotBeListed(t *testing.T) {
	for _, tool := range []string{"list_accounts", "list_identities"} {
		behind := watched(1, "a1", "t-1", "s")
		behind.LineAt = tickNow.Add(-73 * time.Hour)
		w, store, mail := world(behind, watched(2, "gone", "t-2", "s"), longClosed())
		mail.fail[tool] = errors.New("down")
		out, err := w.Tick(context.Background(), tickOwner)
		if err == nil || out.Notice != "" || store.writes != 0 || len(store.rows) != 3 {
			t.Errorf("%s: %+v, %v, rows %+v", tool, out, err, store.rows)
		}
	}
}

// With no address of the person's own, their messages cannot be told from anyone's.
func TestTickChangesNothingWithNoAddressOfTheirOwn(t *testing.T) {
	w, store, mail := world(watched(1, "a1", "t-1", "s"))
	mail.identities = nil
	for _, a := range mail.accounts {
		a["email"] = ""
	}
	if _, err := w.Tick(context.Background(), tickOwner); err == nil || store.writes != 0 {
		t.Fatalf("err %v, writes %d", err, store.writes)
	}
}

const removed = ": non la seguo più, il suo account di posta è stato rimosso."

func TestTickDropsFollowUpsOfARemovedAccount(t *testing.T) {
	expired := watched(3, "gone", "t-3", "scaduta")
	expired.State = StateExpired
	w, store, _ := world(watched(1, "gone", "t-1", "uno"), watched(2, "a1", "t-2", "due"), expired)
	if got := tick(t, w).Notice; got != "«uno»"+removed {
		t.Fatalf("notice %q", got)
	}
	if store.rows[0].State != StateDropped || store.rows[1].State != StateOpen || store.rows[2].State != StateExpired {
		t.Fatalf("rows %+v", store.rows)
	}
	if got := tick(t, w).Notice; got != "" {
		t.Fatalf("told twice: %q", got)
	}
}

// An account list that answers empty lacks every account, the last one removed included.
func TestTickDropsEveryFollowUpWhenNoAccountIsLeft(t *testing.T) {
	w, store, mail := world(watched(1, "a1", "t-1", "uno"), watched(2, "a2", "t-2", "due"))
	mail.accounts, mail.identities = []map[string]any{}, nil
	want := "1. «uno»" + removed + "\n2. «due»" + removed
	if got := tick(t, w).Notice; got != want || store.rows[0].State != StateDropped || store.rows[1].State != StateDropped {
		t.Fatalf("notice %q, rows %+v", got, store.rows)
	}
}

func TestTickPrunesClosedRowsAfterThirtyDays(t *testing.T) {
	old, recent := watched(1, "a1", "t-1", "s"), watched(2, "a1", "t-2", "s")
	old.State, old.ChangedAt = StateAnswered, tickNow.Add(-30*24*time.Hour-time.Second)
	recent.State, recent.ChangedAt = StateExpired, tickNow.Add(-29*24*time.Hour)
	w, store, mail := world(old, recent)
	tick(t, w)
	if len(store.rows) != 1 || store.rows[0].ID != 2 || len(mail.calls) != 0 {
		t.Fatalf("rows %+v, calls %v", store.rows, mail.calls)
	}
}

func TestTickNeedsAnIdentity(t *testing.T) {
	w, store, _ := world()
	if _, err := w.Tick(context.Background(), ""); err == nil || store.lists != 0 {
		t.Fatalf("err %v, lists %d", err, store.lists)
	}
}
