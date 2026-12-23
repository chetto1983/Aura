//go:build db_integration

package toolapprovals

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/google/uuid"
)

// An edit goes from Go to jsonb and back as it was, on every read, with the untouched arguments
// as the park stored them: a big integer, a zero-width space, a line at the end.
func TestAnEditRoundTrips(t *testing.T) {
	f := newFixture(t)
	in := f.input(4, 0, "call")
	in.ExecuteArgs = json.RawMessage(mailArgs)
	in.MessageFields = []string{"subject", "body"}
	parked := f.insert(in)

	message, err := f.store.PendingMessage(f.ctx, f.owner, in.PauseToken)
	want := []approvaltext.FieldValue{{Name: "subject", Value: "Offerta"}, {Name: "body", Value: "Buon\u200bgiorno <Anna> & \"C.\"\n"}}
	if err != nil || !reflect.DeepEqual(message, want) {
		t.Fatalf("PendingMessage = %q, %v; want %q", message, err, want)
	}

	const body = "a\\u0000 \u200b\u2028 </b> & \"q\" \t🙂\r\n"
	edits := map[string]string{"body": body, "subject": "Offerta"}
	var edited Record
	if err := db.WithIdentityTx(f.ctx, f.pool, f.owner, func(q *sqlc.Queries) error {
		rec, err := f.store.DecideTx(f.ctx, q, Decision{PauseToken: in.PauseToken, To: StatusAccepted, Scope: "once"})
		if err != nil {
			return err
		}
		args, changed, err := ApplyEdits(rec, edits)
		if err != nil {
			return err
		}
		edited, err = f.store.EditTx(f.ctx, q, rec.ID, Edit{Args: args, Changed: changed, Fingerprint: parked.Fingerprint, Brief: "nuovo"})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	sent := []approvaltext.FieldValue{{Name: "body", Value: body}}
	records, err := f.store.Open(f.ctx, f.owner, f.conv)
	if err != nil || len(records) != 1 || !reflect.DeepEqual(records[0], edited) {
		t.Fatalf("open = %+v, %v; want what the edit returned, %+v", records, err, edited)
	}
	if !reflect.DeepEqual(edited.OperatorEdits, sent) || edited.Brief != "nuovo" || edited.Status != StatusAccepted {
		t.Fatalf("record = %+v, want the body alone edited", edited)
	}
	var before, after map[string]json.RawMessage
	if json.Unmarshal(parked.ExecuteArgs, &before) != nil || json.Unmarshal(edited.ExecuteArgs, &after) != nil {
		t.Fatalf("arguments = %s", edited.ExecuteArgs)
	}
	var got string
	if err := json.Unmarshal(after["body"], &got); err != nil || got != body {
		t.Fatalf("body = %q, %v; want %q", got, err, body)
	}
	delete(before, "body")
	delete(after, "body")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("untouched arguments = %s, were %s", after, before)
	}

	calls, err := f.store.Calls(f.ctx, f.owner, f.conv)
	if err != nil || len(calls) != 1 || !reflect.DeepEqual(calls[0].Edits, sent) {
		t.Fatalf("calls = %+v, %v", calls, err)
	}
	decided, err := f.store.DecidedBetween(f.ctx, f.owner, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil || len(decided) != 1 || !reflect.DeepEqual(decided[0].Edits, sent) {
		t.Fatalf("decided = %+v, %v", decided, err)
	}
	if _, err := f.store.PendingMessage(f.ctx, f.owner, in.PauseToken); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("the message of an accepted card = %v, want ErrUnavailable", err)
	}
}

// The whole text is the owner's alone, while it waits, and a call that is no message has none.
func TestPendingMessageIsTheOwnersPendingMessage(t *testing.T) {
	f := newFixture(t)
	mail, deletion, invitation := f.input(4, 0, "a"), f.input(4, 1, "b"), f.input(4, 2, "c")
	mail.ExecuteArgs, mail.MessageFields = json.RawMessage(mailArgs), []string{"body"}
	invitation.MessageFields = []string{}
	f.insert(mail)
	f.insert(deletion)
	f.insert(invitation)
	if got, err := f.store.PendingMessage(f.ctx, f.owner, invitation.PauseToken); err != nil || got == nil || len(got) != 0 {
		t.Errorf("nothing to edit: %#v, %v; want an empty list", got, err)
	}
	for name, c := range map[string][2]string{
		"another owner": {f.seedOwner(), mail.PauseToken},
		"no message":    {f.owner, deletion.PauseToken},
		"no record":     {f.owner, uuid.NewString()},
		"no owner":      {"x", mail.PauseToken},
		"no token":      {f.owner, "x"},
	} {
		if got, err := f.store.PendingMessage(f.ctx, c[0], c[1]); !errors.Is(err, ErrUnavailable) || got != nil {
			t.Errorf("%s: %v, %v; want ErrUnavailable", name, got, err)
		}
	}
}

// Only a record accepted in the same transaction takes an edit: never one still waiting, and never
// one already running.
func TestEditTxNeedsAnAcceptedRecord(t *testing.T) {
	f := newFixture(t)
	in := f.input(4, 0, "call")
	in.MessageFields = []string{"body"}
	rec := f.insert(in)
	edit := Edit{Args: json.RawMessage(`{"body":"x"}`), Changed: map[string]string{"body": "x"}, Fingerprint: rec.Fingerprint}
	for name, id := range map[string]string{"pending": rec.ID, "absent": uuid.NewString(), "malformed": "x"} {
		err := db.WithIdentityTx(f.ctx, f.pool, f.owner, func(q *sqlc.Queries) error {
			_, err := f.store.EditTx(f.ctx, q, id, edit)
			return err
		})
		if !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: err = %v, want ErrUnavailable", name, err)
		}
	}
}
