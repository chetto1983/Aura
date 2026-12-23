package push

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

const testConversation = "6d1c5f0e-6b1d-4a53-9f43-0d6d2a3a8f33"

func TestSweepSaysWhatWaits(t *testing.T) {
	for name, c := range map[string]struct {
		waiting     Waiting
		title, body string
	}{
		"an approval":               {Waiting{Kind: WaitingApproval, Title: "Send a message"}, "Aura aspetta la tua conferma", "Send a message"},
		"an approval with no title": {Waiting{Kind: WaitingApproval}, "Aura aspetta la tua conferma", ""},
		"a draft":                   {Waiting{Kind: WaitingDraft, Title: "Titolo segreto"}, "Una bozza da rivedere", ""},
		"a question":                {Waiting{Kind: WaitingQuestion, Title: "Titolo segreto"}, "Aura ha una domanda per te", ""},
		"a kind not known here":     {Waiting{Kind: 42, Title: "Titolo segreto"}, "Aura ha una domanda per te", ""},
	} {
		c.waiting.ConversationID = testConversation
		want := Message{
			Title: c.title, Body: c.body, Path: "/c/" + testConversation, Tag: "waiting-" + testConversation,
			Urgent: true, TTL: 23 * time.Hour,
		}
		if got := c.waiting.message(23 * time.Hour); got != want {
			t.Errorf("%s = %+v, want %+v", name, got, want)
		}
	}
}

// A tool names itself, at any length: its title is cut between two characters so that the notice
// always fits the record, and a notice that fits is left whole.
func TestSendCutsALongTitle(t *testing.T) {
	const limit = 1945 // 2048 less the header, the seal and the delimiter
	service, phone, pair := newPushService(t, http.StatusCreated), newBrowser(t), testPair(t)
	sent := func(body string) (payload, shown string) {
		t.Helper()
		if err := service.sendTo(t, phone, pair, Message{Title: "Aura", Body: body, Path: "/c/42", Tag: "waiting-42"}); err != nil {
			t.Fatalf("a body of %d bytes is not sent: %v", len(body), err)
		}
		payload = phone.open(t, service.body)
		var got declarative
		if err := json.Unmarshal([]byte(payload), &got); err != nil {
			t.Fatalf("the device cannot read %q: %v", payload, err)
		}
		return payload, got.Notification.Body
	}
	empty, _ := sent("")
	room := limit - len(empty)
	if payload, shown := sent(strings.Repeat("a", room)); shown != strings.Repeat("a", room) || len(payload) != limit {
		t.Errorf("a body that just fits was cut to %d of %d bytes", len(shown), room)
	}
	for name, body := range map[string]string{
		"one byte too long": strings.Repeat("a", room+1),
		"two bytes each":    strings.Repeat("è", 2000),
		"three bytes each":  strings.Repeat("€", 2000),
		"four bytes each":   strings.Repeat("🎈", 2000),
		"mixed":             strings.Repeat("aè€🎈", 1000),
		"escaped":           strings.Repeat("<", 2000),
	} {
		payload, shown := sent(body)
		if len(payload) > limit || !utf8.ValidString(shown) || strings.ContainsRune(shown, utf8.RuneError) {
			t.Errorf("%s: %d bytes, shown as %q", name, len(payload), shown)
		}
		start, cut := strings.CutSuffix(shown, "…")
		if !cut || (start == "" && name != "escaped") || !strings.HasPrefix(body, start) {
			t.Errorf("%s: shown as %q, want the title's start and an ellipsis", name, shown)
		}
	}
}

// captureLog collects what the daemon logs until the test ends.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	return &log
}

type waitingFunc func() (Waiting, error)

func (f waitingFunc) Waiting(context.Context, string, string) (Waiting, error) { return f() }

func neverQuiet(context.Context, string) (time.Time, bool) { return time.Time{}, false }

// With the database down a sweep says so and comes back: nothing is read, nothing is sent.
func TestSweepSurvivesItsDatabase(t *testing.T) {
	store, err := New(unreachablePool(t), strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	log := captureLog(t)
	store.NewSweeper(waitingFunc(func() (Waiting, error) {
		t.Error("a pause was read without a notice")
		return Waiting{}, nil
	}), neverQuiet).SweepNow(t.Context())
	if !strings.Contains(log.String(), "push: ") {
		t.Errorf("the log says %q, want the failure", log)
	}
}
