package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
)

const mailAlertIdentity = "11111111-1111-1111-1111-111111111111"

func neverOpened(t *testing.T) mailCallerOpener {
	return func(context.Context) (mailalert.Caller, func(), error) {
		t.Fatal("a usage error must not open a session")
		return nil, nil, nil
	}
}

func TestMailAlertUsage(t *testing.T) {
	for name, args := range map[string][]string{
		"no verb":          nil,
		"an unknown verb":  {"report"},
		"no identity":      {"probe"},
		"an empty one":     {"probe", "--identity="},
		"window zero":      {"probe", "--identity=" + mailAlertIdentity, "--window=0"},
		"window not count": {"probe", "--identity=" + mailAlertIdentity, "--window=all"},
		"a stray argument": {"probe", "--identity=" + mailAlertIdentity, "extra"},
	} {
		var out, errOut bytes.Buffer
		if code := mailAlertMain(context.Background(), args, &out, &errOut, neverOpened(t)); code != exitUsage {
			t.Fatalf("%s: exit %d, want %d", name, code, exitUsage)
		}
		if !strings.Contains(errOut.String(), mailAlertUsage) || out.Len() != 0 {
			t.Fatalf("%s: out %q, err %q", name, out.String(), errOut.String())
		}
	}
}

// answers is a mail session with one account and two messages whose sender and subject must not
// reach the probe's text.
type answers struct{ identity *string }

func (a answers) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	*a.identity = identityctx.IdentityID(ctx)
	at := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	rows := []map[string]any{
		{"id": "msg-secret-1", "account_id": "a1", "date": at, "subject": "Salary review", "from": map[string]any{"name": "Ada", "email": "ada.secret@example.test"}},
	}
	var out any
	switch tool {
	case "list_accounts":
		out = map[string]any{"accounts": []map[string]any{{"id": "a1", "email": "me.secret@example.test", "provider": "gmail", "mail_sync": true}}}
	case "list_folders":
		out = map[string]any{"folders": []map[string]any{{"id": "f1", "account_id": "a1", "role": "sent"}}}
	case "list_messages":
		out = map[string]any{"messages": rows}
	case "search_messages":
		out = map[string]any{"messages": []any{}}
	case "read_message":
		out = map[string]any{"id": "msg-secret-1", "body": "the body", "subject": "Salary review"}
	default:
		out = map[string]any{}
	}
	b, err := json.Marshal(out)
	return string(b), err
}

func TestMailAlertProbePrintsNoMail(t *testing.T) {
	var seen string
	open := func(context.Context) (mailalert.Caller, func(), error) {
		return answers{identity: &seen}, func() {}, nil
	}
	var out, errOut bytes.Buffer
	args := []string{"probe", "--identity=" + mailAlertIdentity}
	if code := mailAlertMain(context.Background(), args, &out, &errOut, open); code != 0 {
		t.Fatalf("exit %d, err %q", code, errOut.String())
	}
	if seen != mailAlertIdentity {
		t.Fatalf("the calls ran as %q", seen)
	}
	text := out.String()
	for _, secret := range []string{"secret", "Salary", "Ada", "example.test", "the body"} {
		if strings.Contains(text, secret) {
			t.Fatalf("the probe printed %q: %s", secret, text)
		}
	}
	for _, want := range []string{"accounts: 1", "window_mails: 1", "sent_search: true", "failing: none"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %s", want, text)
		}
	}
}

func TestMailAlertOpenFailureExitsOne(t *testing.T) {
	open := func(context.Context) (mailalert.Caller, func(), error) { return nil, nil, errors.New("no mail mount") }
	var out, errOut bytes.Buffer
	args := []string{"probe", "--identity=" + mailAlertIdentity}
	if code := mailAlertMain(context.Background(), args, &out, &errOut, open); code != 1 || out.Len() != 0 {
		t.Fatalf("exit %d, out %q", code, out.String())
	}
}
