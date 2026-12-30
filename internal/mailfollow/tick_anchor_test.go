package mailfollow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/mcp"
)

const (
	unanswered = "Ada Rossi non ha ancora risposto alla tua mail «uno» del 21 dicembre.\nVuoi che prepari un sollecito?"
	lost       = "Non trovo più la mail «uno» nella posta: smetto di seguirla."
)

func anchorReads(mail *fakeGofer) (n int) {
	for _, c := range mail.calls {
		if strings.HasPrefix(c, "read_message") {
			n++
		}
	}
	return n
}

func TestTickReadsTheAnchorOnlyOfAMailItTells(t *testing.T) {
	answered := due(2, "a1", "t-2", "due")
	w, _, mail := world(watched(1, "a1", "t-1", "s"), answered, expired(3, "a1", "t-3", "s"), undelivered(4), due(5, "a2", "t-5", "uno"))
	replyFrom(mail, "a1", "t-2", "Ada", tickNow.Add(-time.Minute))
	if got := tick(t, w).Notice; got != "1. Ada ha risposto alla tua mail «due».\n\n2. "+unanswered {
		t.Fatalf("notice %q", got)
	}
	if anchorReads(mail) != 2 || mail.count("read_message a1/t-2") != 1 || mail.count("read_message a2/t-5") != 1 {
		t.Fatalf("calls %v", mail.calls)
	}
	// Nor is it read while the notice has to wait for working hours.
	w, _, mail = world(due(1, "a1", "t-1", "s"))
	w.Now = func() time.Time { return tickNow.Add(10 * time.Hour) }
	if out := tick(t, w); out.Notice != "" || anchorReads(mail) != 0 {
		t.Fatalf("%+v, calls %v", out, mail.calls)
	}
}

// Gofer gave the conversation another id: its reply is there, dated after the line.
func TestTickFollowsAConversationToItsNewThread(t *testing.T) {
	for name, c := range map[string]struct {
		moves []string
		reply bool
		want  string
	}{
		"a reply waits there": {[]string{"t-2"}, true, "Ada ha risposto alla tua mail «uno»."},
		"nobody wrote":        {[]string{"t-2"}, false, unanswered},
		"moved twice":         {[]string{"t-2", "t-3"}, true, "Ada ha risposto alla tua mail «uno»."},
		"moved twice, silent": {[]string{"t-2", "t-3"}, false, unanswered},
	} {
		row := due(1, "a1", "t-1", "uno")
		w, store, mail := world(row)
		for _, thread := range c.moves {
			mail.threads["a1/t-1"] = thread
			out := tick(t, w)
			moved := row
			moved.ThreadID = thread
			if out.Notice != "" || out.Buttons != nil || store.rows[0] != moved {
				t.Fatalf("%s: %+v, row %+v", name, out, store.rows[0])
			}
		}
		if c.reply {
			replyFrom(mail, "a1", c.moves[len(c.moves)-1], "Ada", tickNow.Add(-90*time.Minute))
		}
		if got := tick(t, w).Notice; got != c.want {
			t.Errorf("%s: notice %q", name, got)
		}
		if got := tick(t, w).Notice; got != "" {
			t.Errorf("%s: told twice %q", name, got)
		}
	}
}

func TestTickDropsInSilenceAConversationMergedIntoAFollowedOne(t *testing.T) {
	for _, state := range []State{StateOpen, StateExpired, StateUndelivered} {
		other := watched(2, "a1", "t-2", "due")
		other.State = state
		w, store, mail := world(due(1, "a1", "t-1", "uno"), other)
		mail.threads["a1/t-1"] = "t-2"
		out := tick(t, w)
		if out.Notice != "" || out.Buttons != nil || store.rows[0].State != StateDropped || store.rows[1] != other {
			t.Fatalf("%s: %+v, rows %+v", state, out, store.rows)
		}
		replyFrom(mail, "a1", "t-2", "Ada", tickNow.Add(-time.Minute))
		if got := tick(t, w).Notice; got != "Ada ha risposto alla tua mail «due»." {
			t.Errorf("%s: notice %q", state, got)
		}
	}
}

// A closed row watches nothing: leaving the conversation to it would leave it to nobody.
func TestTickTakesAThreadOverFromAClosedRow(t *testing.T) {
	for _, state := range []State{StateAnswered, StateDropped} {
		closed := watched(2, "a1", "t-2", "due")
		closed.State = state
		w, store, mail := world(due(1, "a1", "t-1", "uno"), closed)
		mail.threads["a1/t-1"] = "t-2"
		if out := tick(t, w); out.Notice != "" || len(store.rows) != 1 || store.rows[0].ThreadID != "t-2" {
			t.Fatalf("%s: %+v, rows %+v", state, out, store.rows)
		}
		if got := tick(t, w).Notice; got != unanswered {
			t.Errorf("%s: notice %q", state, got)
		}
	}
}

func TestTickTellsOnceThatAConversationIsGone(t *testing.T) {
	defer func(l *slog.Logger) { slog.SetDefault(l) }(slog.Default())
	var log bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	w, store, mail := world(due(1, "a1", "t-1", "uno"))
	mail.threads["a1/t-1"] = ""
	out := tick(t, w)
	if out.Notice != lost || out.Buttons != nil || out.Summary != "open=1 answered=0 removed=1 unread=none" {
		t.Fatalf("%+v", out)
	}
	if store.rows[0].State != StateDropped || anchorReads(mail) != 1 {
		t.Fatalf("row %+v, calls %v", store.rows[0], mail.calls)
	}
	if !strings.Contains(log.String(), `follow_id=1 account_id=a1 reason="conversation gone"`) || strings.Contains(log.String(), "uno") {
		t.Fatalf("log %q", log.String())
	}
	if got := tick(t, w).Notice; got != "" {
		t.Fatalf("told twice %q", got)
	}
}

// Whatever else read_message answers says nothing of the conversation: its deadline waits, the others
// of the account are told, and an hour of it is an outage like any other.
func TestTickKeepsTheDeadlineWhenTheAnchorCannotBeRead(t *testing.T) {
	answers := func(text string) func(*fakeGofer) {
		return func(m *fakeGofer) {
			m.fail["read_message/a1/t-1"] = mcp.DecodeToolCallError("mail", "read_message", text)
		}
	}
	for name, spoil := range map[string]func(*fakeGofer){
		"no connection": func(m *fakeGofer) { m.fail["read_message/a1/t-1"] = errors.New("502") },
		"no download": answers("the message's body couldn't be downloaded from the mail server: " +
			"NO [NONEXISTENT] no message with that ID"),
		"another tool's words": answers("no folder with that ID (see list_folders)"),
		"the same words, not from the tool": func(m *fakeGofer) {
			m.fail["read_message/a1/t-1"] = errors.New("no message with that ID")
		},
	} {
		first, second := due(1, "a1", "t-1", "uno"), due(2, "a1", "t-2", "due")
		w, store, mail := world(first, second)
		now := tickNow
		w.Now = func() time.Time { return now }
		spoil(mail)
		out := tick(t, w)
		first.FailingSince = tickNow
		if out.Notice != "Ada Rossi non ha ancora risposto alla tua mail «due» del 21 dicembre.\nVuoi che prepari un sollecito?" || store.rows[0] != first ||
			store.rows[1].State != StateExpired || !strings.HasSuffix(out.Summary, "unread=Gmail") {
			t.Errorf("%s: %+v, rows %+v", name, out, store.rows)
		}
		now = tickNow.Add(time.Hour)
		if got := tick(t, w).Notice; got != outage {
			t.Errorf("%s: after an hour %q", name, got)
		}
		clear(mail.fail)
		if got := tick(t, w).Notice; got != unanswered {
			t.Errorf("%s: then %q", name, got)
		}
		if failing(store) != 0 {
			t.Errorf("%s: the clock runs on %+v", name, store.rows)
		}
	}
}

// The reply is told although an anchor of the same account hangs, and the other account goes on.
func TestTickTellsAReplyWhileAnAnchorHangs(t *testing.T) {
	defer func(d time.Duration) { accountReadTimeout = d }(accountReadTimeout)
	accountReadTimeout = 20 * time.Millisecond
	w, store, mail := world(due(1, "a1", "t-1", "uno"), watched(2, "a1", "t-2", "due"), due(3, "a2", "t-3", "tre"))
	replyFrom(mail, "a1", "t-2", "Ada", tickNow.Add(-time.Minute))
	mail.hang = "a1/t-1"
	want := "1. Ada ha risposto alla tua mail «due».\n\n2. Ada Rossi non ha ancora risposto alla tua mail «tre» del 21 dicembre.\nVuoi che prepari un sollecito?"
	if got := tick(t, w).Notice; got != want {
		t.Fatalf("notice %q", got)
	}
	if store.rows[0].State != StateOpen || !store.rows[0].FailingSince.Equal(tickNow) {
		t.Fatalf("row %+v", store.rows[0])
	}
}

// The run ends at the anchor: what was told is told, and the account has not failed.
func TestTickEndsAtAnAnchorWithoutBlamingTheAccount(t *testing.T) {
	for name, reply := range map[string]bool{"a reply was told": true, "nothing was": false} {
		w, store, mail := world(due(1, "a1", "t-1", "uno"), watched(2, "a1", "t-2", "due"))
		if reply {
			replyFrom(mail, "a1", "t-2", "Ada", tickNow.Add(-time.Minute))
		}
		mail.hang = "a1/t-1"
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		out, err := w.Tick(ctx, tickOwner)
		if reply && (err != nil || out.Notice != "Ada ha risposto alla tua mail «due».") || !reply && !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: %+v, %v", name, out, err)
		}
		if store.rows[0].State != StateOpen || failing(store) != 0 {
			t.Errorf("%s: rows %+v", name, store.rows)
		}
	}
}

// The person stops the follow-up, or follows the conversation again, while its anchor is read.
func TestTickChangesOnlyTheRowWhoseAnchorItRead(t *testing.T) {
	stopped := func(f *Follow) { f.State = StateDropped }
	again := func(f *Follow) { f.Deadline, f.AnchorID = tickNow.Add(48*time.Hour), "a1/t-1 again" }
	elsewhere := func(f *Follow) { f.ThreadID = "t-7" }
	for name, c := range map[string]struct {
		thread string
		meet   func(*Follow)
	}{
		"gone, stopped": {"", stopped}, "gone, followed again": {"", again},
		"moved, stopped": {"t-2", stopped}, "moved, moved already": {"t-2", elsewhere},
		"merged, followed again": {"t-3", again},
	} {
		w, store, mail := world(due(1, "a1", "t-1", "uno"), watched(2, "a1", "t-3", "due"))
		mail.threads["a1/t-1"] = c.thread
		want := store.rows[0]
		c.meet(&want)
		store.beforeSwap = func() { c.meet(&store.rows[0]) }
		if out := tick(t, w); out.Notice != "" || store.rows[0] != want {
			t.Errorf("%s: %+v, row %+v", name, out, store.rows[0])
		}
	}
}

func TestTickTwiceAtOnceTellsAGoneConversationOnce(t *testing.T) {
	w, _, mail := world(due(1, "a1", "t-1", "uno"))
	mail.threads["a1/t-1"] = ""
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
	if both := <-notices + <-notices; both != lost {
		t.Fatalf("told %q", both)
	}
}

// An anchor is read for each line the notice has room for, no more.
func TestTickReadsNoMoreAnchorsThanItCanTell(t *testing.T) {
	var rows []Follow
	for i := range 13 {
		rows = append(rows, due(int64(i+1), "a1", fmt.Sprintf("t-%d", i), "s"))
	}
	w, _, mail := world(rows...)
	replyFrom(mail, "a1", "t-12", "Ada", tickNow.Add(-time.Minute))
	out := tick(t, w)
	if anchorReads(mail) != noticeItems || out.Summary != "open=13 answered=1 removed=0 expired=9 unread=none" {
		t.Fatalf("%d anchors, %q", anchorReads(mail), out.Summary)
	}
	if out = tick(t, w); out.Summary != "open=3 answered=0 removed=0 expired=3 unread=none" {
		t.Fatalf("then %q", out.Summary)
	}
}

// The database fails on the moved row: what the sweep told stays told.
func TestTickTellsTheRestWhenAMoveFails(t *testing.T) {
	w, store, mail := world(due(1, "a1", "t-1", "uno"), due(2, "a1", "t-2", "due"))
	mail.threads["a1/t-1"] = "t-9"
	store.fail["thread"] = errors.New("the database went away")
	out := tick(t, w)
	if !strings.HasPrefix(out.Notice, "Ada Rossi non ha ancora risposto alla tua mail «due»") || !strings.HasSuffix(out.Summary, " failed=store") {
		t.Fatalf("%+v", out)
	}
}
