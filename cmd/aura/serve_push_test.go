package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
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
		if store, ok := pushStore(c.chat); ok != c.want || (store != nil) != c.want {
			t.Errorf("%s: pushStore = %v, %t; want wired %t", name, store, ok, c.want)
		}
		if notices := newPushNotices(c.chat); (notices != nil) != c.want {
			t.Errorf("%s: newPushNotices = %v; want wired %t", name, notices, c.want)
		}
	}
}

// onePause answers for one pause and the card it may have.
type onePause struct {
	pause             askuser.Pending
	pauseErr, cardErr error
	title             string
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

// What a pause is comes from the context the host wrote, whatever its kind says: the model writes
// the kind of an ask_user question.
func TestWaitingPausesTellsWhatAPauseIs(t *testing.T) {
	pause := func(kind, resumeContext string) askuser.Pending {
		return askuser.Pending{
			ConversationID: "c", Kind: kind, Question: "Titolo segreto?", ResumeContext: json.RawMessage(resumeContext),
		}
	}
	worker := pause("clarification", `{"decision_policy":{}}`)
	worker.OwningWorkerID = "w1"
	for name, c := range map[string]struct {
		read onePause
		want push.Waiting
	}{
		"a gateway approval":        {onePause{pause: pause("approval", `{"type":"tool_approval"}`), title: "Send a message"}, push.Waiting{Open: true, Kind: push.WaitingApproval, Title: "Send a message"}},
		"an approval with no title": {onePause{pause: pause("approval", `{"type":"tool_approval"}`)}, push.Waiting{Open: true, Kind: push.WaitingApproval}},
		"a draft":                   {onePause{pause: pause("approval", `{"type":"message_draft","draft_id":"d"}`), title: "x"}, push.Waiting{Open: true, Kind: push.WaitingDraft}},
		"a question":                {onePause{pause: pause("clarification", ``), title: "x"}, push.Waiting{Open: true}},
		"a yes or no question":      {onePause{pause: pause("approval", `{"type":"gateway_approval"}`), title: "x"}, push.Waiting{Open: true}},
		"a worker's question":       {onePause{pause: worker}, push.Waiting{Open: true}},
		"answered":                  {onePause{pauseErr: fmt.Errorf("get: %w", askuser.ErrPauseNotFound)}, push.Waiting{}},
		"expired":                   {onePause{pauseErr: fmt.Errorf("get: %w", askuser.ErrPauseExpired)}, push.Waiting{}},
	} {
		if c.want.Open {
			c.want.ConversationID = "c"
		}
		if got, err := (waitingPauses{pauses: c.read, cards: c.read}).Waiting(t.Context(), "anna", "token"); err != nil || got != c.want {
			t.Errorf("%s = %+v, %v; want %+v", name, got, err, c.want)
		}
	}
	for name, read := range map[string]onePause{
		"the pause": {pause: pause("clarification", ``), pauseErr: errors.New("down")},
		"the card":  {pause: pause("clarification", ``), cardErr: errors.New("down")},
	} {
		if got, err := (waitingPauses{pauses: read, cards: read}).Waiting(t.Context(), "anna", "token"); err == nil || got.Open {
			t.Errorf("%s unread = %+v, %v; want an error and nothing open", name, got, err)
		}
	}
}
