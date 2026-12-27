package push

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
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
	}), nil, neverQuiet).SweepNow(t.Context())
	if !strings.Contains(log.String(), "push: ") {
		t.Errorf("the log says %q, want the failure", log)
	}
}
