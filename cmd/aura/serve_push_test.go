package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/push"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// The switch is wired only where a device can be kept and sealed; anywhere else the daemon starts
// without it.
func TestPushStoreNeedsADatabaseAndItsSecret(t *testing.T) {
	// The pool dials nothing until it is asked for a connection.
	pool, err := pgxpool.New(t.Context(), "postgres://aura@127.0.0.1:1/aura")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	secret := strings.Repeat("a", 64)
	for name, c := range map[string]struct {
		chat *chatEnv
		want bool
	}{
		"no database":  {&chatEnv{cfg: &config.Config{AuthulaSecret: secret}}, false},
		"no secret":    {&chatEnv{pool: pool, cfg: &config.Config{}}, false},
		"a bad secret": {&chatEnv{pool: pool, cfg: &config.Config{AuthulaSecret: "abc"}}, false},
		"both":         {&chatEnv{pool: pool, cfg: &config.Config{AuthulaSecret: secret}}, true},
	} {
		store := pushStore(c.chat)
		if (store != nil) != c.want {
			t.Errorf("%s: pushStore = %v; want wired %t", name, store, c.want)
		}
		if notices := newPushNotices(c.chat, store); (notices != nil) != c.want {
			t.Errorf("%s: newPushNotices = %v; want wired %t", name, notices, c.want)
		}
	}
}

// onePause answers for one pause, with the card and the draft it may have.
type onePause struct {
	pause                       askuser.Pending
	pauseErr, cardErr, draftErr error
	title                       string
	draft                       messagedrafts.Draft
}

func (o onePause) GetByToken(ctx context.Context, token string) (askuser.Pending, error) {
	if identityctx.IdentityID(ctx) != "anna" || token != "token" {
		return askuser.Pending{}, fmt.Errorf("asked for %s as %q", token, identityctx.IdentityID(ctx))
	}
	return o.pause, o.pauseErr
}

func (o onePause) Titles(_ context.Context, ownerID string, tokens []string) (map[string]toolapprovals.Heading, error) {
	if ownerID != "anna" || len(tokens) != 1 || tokens[0] != "token" {
		return nil, fmt.Errorf("asked for %v as %q", tokens, ownerID)
	}
	return map[string]toolapprovals.Heading{"token": {Title: o.title, Recipients: "mario@example.it", Subject: "Titolo segreto"}}, o.cardErr
}

func (o onePause) Get(_ context.Context, ownerID, draftID string) (messagedrafts.Draft, error) {
	if ownerID != "anna" || draftID != "d" {
		return messagedrafts.Draft{}, fmt.Errorf("asked for %s as %q", draftID, ownerID)
	}
	return o.draft, o.draftErr
}

// What a pause is comes from the context the host wrote, whatever its kind says: the model writes
// the kind of an ask_user question. It closes with its draft, or when its own time is over.
func TestWaitingPausesTellsWhatAPauseIs(t *testing.T) {
	written := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	pause := func(kind, resumeContext string) askuser.Pending {
		return askuser.Pending{
			ConversationID: "c", Kind: kind, Question: "Titolo segreto?", ResumeContext: json.RawMessage(resumeContext),
			CreatedAt: written,
		}
	}
	const review = `{"type":"message_draft","draft_id":"d"}`
	draft := func(status messagedrafts.Status, expiresIn, sendIn time.Duration) messagedrafts.Draft {
		d := messagedrafts.Draft{Status: status, ExpiresAt: written.Add(expiresIn)}
		if sendIn != 0 {
			d.SendAt = written.Add(sendIn)
		}
		return d
	}
	const pending, half = messagedrafts.StatusPending, 30 * time.Minute
	worker := pause("clarification", `{"decision_policy":{}}`)
	worker.OwningWorkerID = "w1"
	open := func(kind push.WaitingKind, title string, closesIn time.Duration) push.Waiting {
		w := push.Waiting{Open: true, ConversationID: "c", Kind: kind, Title: title}
		if closesIn != 0 {
			w.Closes = written.Add(closesIn)
		}
		return w
	}
	for name, c := range map[string]struct {
		read onePause
		ttl  time.Duration
		want push.Waiting
	}{
		"a gateway approval":        {onePause{pause: pause("approval", `{"type":"tool_approval"}`), title: "Send a message"}, time.Hour, open(push.WaitingApproval, "Send a message", time.Hour)},
		"an approval with no title": {onePause{pause: pause("approval", `{"type":"tool_approval"}`)}, 0, open(push.WaitingApproval, "", 0)},
		"a draft":                   {onePause{pause: pause("approval", review), title: "x", draft: draft(pending, half, 0)}, 48 * time.Hour, open(push.WaitingDraft, "", half)},
		"a draft, pauses for ever":  {onePause{pause: pause("approval", review), draft: draft(pending, half, 0)}, 0, open(push.WaitingDraft, "", half)},
		"a draft after its pause":   {onePause{pause: pause("approval", review), draft: draft(pending, half, 0)}, time.Minute, open(push.WaitingDraft, "", time.Minute)},
		"a scheduled draft":         {onePause{pause: pause("approval", review), draft: draft(pending, 75*time.Minute, time.Hour)}, 48 * time.Hour, open(push.WaitingDraft, "", time.Hour)},
		"a draft already sent":      {onePause{pause: pause("approval", review), draft: draft(messagedrafts.StatusSent, half, 0)}, 0, push.Waiting{}},
		"a draft that is gone":      {onePause{pause: pause("approval", review), draftErr: messagedrafts.ErrUnavailable}, 0, push.Waiting{}},
		"a question":                {onePause{pause: pause("clarification", ``), title: "x"}, time.Hour, open(push.WaitingQuestion, "", time.Hour)},
		"a yes or no question":      {onePause{pause: pause("approval", `{"type":"gateway_approval"}`), title: "x"}, 0, open(push.WaitingQuestion, "", 0)},
		"a worker's question":       {onePause{pause: worker}, 0, open(push.WaitingQuestion, "", 0)},
		"answered":                  {onePause{pauseErr: fmt.Errorf("get: %w", askuser.ErrPauseNotFound)}, time.Hour, push.Waiting{}},
		"expired":                   {onePause{pauseErr: fmt.Errorf("get: %w", askuser.ErrPauseExpired)}, time.Hour, push.Waiting{}},
	} {
		reader := waitingPauses{pauses: c.read, pauseTTL: c.ttl, cards: c.read, drafts: c.read}
		if got, err := reader.Waiting(t.Context(), "anna", "token"); err != nil || got != c.want {
			t.Errorf("%s = %+v, %v; want %+v", name, got, err, c.want)
		}
	}
	for name, read := range map[string]onePause{
		"the pause": {pause: pause("clarification", ``), pauseErr: errors.New("down")},
		"the card":  {pause: pause("clarification", ``), cardErr: errors.New("down")},
		"the draft": {pause: pause("approval", review), draftErr: errors.New("down"), draft: draft(pending, half, 0)},
	} {
		if got, err := (waitingPauses{pauses: read, cards: read, drafts: read}).Waiting(t.Context(), "anna", "token"); err == nil || got.Open {
			t.Errorf("%s unread = %+v, %v; want an error and nothing open", name, got, err)
		}
	}
}
