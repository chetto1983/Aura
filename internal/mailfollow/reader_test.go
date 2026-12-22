package mailfollow

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/gofermail"
)

// fakeMail answers as the fork's handlers do.
type fakeMail struct {
	answers map[string]any
	args    map[string]map[string]any
	fail    map[string]error
}

func (f *fakeMail) Call(_ context.Context, tool string, args map[string]any) (string, error) {
	if f.args == nil {
		f.args = map[string]map[string]any{}
	}
	f.args[tool] = args
	if err := f.fail[tool]; err != nil {
		return "", err
	}
	b, err := json.Marshal(f.answers[tool])
	return string(b), err
}

var own = map[string]bool{"me@example.com": true, "me@example.org": true}

func address(name, email string) map[string]any {
	return map[string]any{"name": name, "email": email}
}

// message is the fork's mcpMessage: the summary's fields flattened, with the body's.
func message() map[string]any {
	return map[string]any{
		"id": "41", "account_id": "a1", "folder_id": "7", "date": "2026-12-18T17:05:09+01:00",
		"from": address("Me", "ME@example.com"), "to": []any{address("Mario Rossi", "mario@example.net")},
		"subject": "Ricambi pressa 3", "thread_id": "t-9", "format": "text", "body": "x", "truncated": true, "read": true,
	}
}

func readAnchor(t *testing.T, m map[string]any) (Follow, error) {
	t.Helper()
	return ReadAnchor(context.Background(), &fakeMail{answers: map[string]any{"read_message": m}}, own, "a1", "41")
}

func TestReadAnchorTakesThreadAndHeaders(t *testing.T) {
	mail := &fakeMail{answers: map[string]any{"read_message": message()}}
	got, err := ReadAnchor(context.Background(), mail, own, "a1", "41")
	if err != nil {
		t.Fatal(err)
	}
	want := Follow{
		Account: "a1", ThreadID: "t-9", AnchorID: "41", Counterpart: "Mario Rossi", Subject: "Ricambi pressa 3",
		AnchorAt: time.Date(2026, 12, 18, 16, 5, 9, 0, time.UTC),
	}
	if !got.AnchorAt.Equal(want.AnchorAt) {
		t.Fatalf("anchor at %s", got.AnchorAt)
	}
	got.AnchorAt = want.AnchorAt
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if mail.args["read_message"]["max_chars"] != 1 || mail.args["read_message"]["message_id"] != "41" {
		t.Fatalf("read_message args %v", mail.args["read_message"])
	}
}

func TestReadAnchorRefusesWhatItCannotFollow(t *testing.T) {
	for name, spoil := range map[string]func(map[string]any){
		"no thread":       func(m map[string]any) { delete(m, "thread_id") },
		"another account": func(m map[string]any) { m["account_id"] = "a2" },
		"no date":         func(m map[string]any) { m["date"] = "" },
		"a bad date":      func(m map[string]any) { m["date"] = "yesterday" },
		"sent, no To":     func(m map[string]any) { delete(m, "to") },
		"received, no From": func(m map[string]any) {
			m["from"] = address("", "")
		},
	} {
		m := message()
		spoil(m)
		if got, err := readAnchor(t, m); err == nil {
			t.Errorf("%s: followed %+v", name, got)
		} else if strings.Contains(err.Error(), "Ricambi") || strings.Contains(err.Error(), "Mario") {
			t.Errorf("%s: the error carries the mail's text: %v", name, err)
		}
	}
	absent := &fakeMail{fail: map[string]error{"read_message": gofermail.ErrNotConfigured}}
	if _, err := ReadAnchor(context.Background(), absent, own, "a1", "41"); !errors.Is(err, gofermail.ErrNotConfigured) {
		t.Fatalf("err %v", err)
	}
}

func TestCounterpartIsTheOtherParty(t *testing.T) {
	sent := message()
	sent["to"] = []any{address("", "me@example.org"), address("", "Anna@Example.net")}
	received := message()
	received["from"] = address("Anna", "anna@example.net")
	received["to"] = []any{address("", "me@example.com")}
	// A mail between the person's own accounts still awaits the one it was written to.
	toSelf := message()
	toSelf["to"] = []any{address("", "me@example.org")}
	for name, c := range map[string]struct {
		m    map[string]any
		want string
	}{
		"sent": {sent, "anna@example.net"}, "received": {received, "Anna"}, "to oneself": {toSelf, "me@example.org"},
	} {
		got, err := readAnchor(t, c.m)
		if err != nil || got.Counterpart != c.want {
			t.Errorf("%s: counterpart %q, err %v, want %q", name, got.Counterpart, err, c.want)
		}
	}
}

func TestReadAnchorPutsMailTextOnOneBoundedLine(t *testing.T) {
	m := message()
	m["subject"] = "a\x00b\r\nsecond\tline " + strings.Repeat("è", 10000)
	m["to"] = []any{address("Mario\nRossi\x00", "mario@example.net")}
	got, err := readAnchor(t, m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got.Subject, "ab second line è") || utf8.RuneCountInString(got.Subject) != maxTextRunes {
		t.Fatalf("subject %d runes: %.40q", utf8.RuneCountInString(got.Subject), got.Subject)
	}
	if got.Counterpart != "Mario Rossi" {
		t.Fatalf("counterpart %q", got.Counterpart)
	}
}

func TestOwnAddressesJoinsIdentitiesAndAccounts(t *testing.T) {
	mail := &fakeMail{answers: map[string]any{
		"list_identities": map[string]any{"identities": []any{
			map[string]any{"account_id": "a1", "email": "Alias <ALIAS@example.com>"},
		}},
		// An account that does not sync mail is still the person's own address.
		"list_accounts": map[string]any{"accounts": []any{
			map[string]any{"id": "a1", "email": "Me@Example.com", "mail_sync": true},
			map[string]any{"id": "a2", "email": "cal@example.org", "mail_sync": false},
			map[string]any{"id": "a3", "email": ""},
		}},
	}}
	got, err := OwnAddresses(context.Background(), mail)
	if err != nil || len(got) != 3 || !got["alias@example.com"] || !got["me@example.com"] || !got["cal@example.org"] {
		t.Fatalf("own %v, err %v", got, err)
	}
	for _, tool := range []string{"list_identities", "list_accounts"} {
		mail.fail = map[string]error{tool: errors.New("down")}
		if _, err := OwnAddresses(context.Background(), mail); err == nil {
			t.Errorf("%s failing must be an error", tool)
		}
	}
	empty := &fakeMail{answers: map[string]any{"list_identities": map[string]any{}, "list_accounts": map[string]any{}}}
	if _, err := OwnAddresses(context.Background(), empty); err == nil {
		t.Error("no own address at all must be an error: every anchor would read as received")
	}
}
