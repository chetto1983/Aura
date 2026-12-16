package mailalert

import (
	"context"
	"testing"
	"time"
)

func twoAccounts() *fakeGofer {
	return &fakeGofer{
		accounts: []map[string]any{account("a1", "gmail"), account("a2", "outlook")},
		folders: []map[string]any{
			{"id": "a1-inbox", "account_id": "a1", "role": "inbox"},
			{"id": "a2-inbox", "account_id": "a2", "role": "inbox"},
			{"id": "a1-sent", "account_id": "a1", "role": "sent"},
		},
		inbox: map[string][]map[string]any{},
	}
}

func TestInboxReadsEveryAccountSince(t *testing.T) {
	now := fixedNow()
	since := now.Add(-48 * time.Hour)
	g := twoAccounts()
	g.inbox["a1"] = []map[string]any{
		row("1", "a1", "ADA@X.it", now.Add(-time.Hour)),
		row("2", "a1", "old@x.it", since.Add(-time.Minute)),
	}
	g.inbox["a2"] = []map[string]any{
		row("3", "a2", "Bob <Bob@Y.it>", now.Add(-2*time.Hour)),
		row("4", "a2", "older@y.it", since.Add(-time.Hour)),
	}
	mails, failed, err := Inbox(context.Background(), g, since)
	if err != nil || len(failed) != 0 {
		t.Fatalf("err %v, failed %v", err, failed)
	}
	if len(mails) != 2 || mails[0].ID != "1" || mails[1].ID != "3" {
		t.Fatalf("mails = %+v", mails)
	}
	if mails[0].From != "ada@x.it" || mails[1].From != "bob@y.it" || !mails[0].Inbox {
		t.Fatalf("from = %q, %q", mails[0].From, mails[1].From)
	}
}

func TestInboxKeepsGoingWhenOneAccountFails(t *testing.T) {
	now := fixedNow()
	g := twoAccounts()
	g.failList = map[string]bool{"a1": true}
	g.inbox["a2"] = []map[string]any{row("3", "a2", "bob@y.it", now.Add(-time.Hour))}
	mails, failed, err := Inbox(context.Background(), g, now.Add(-time.Hour*48))
	if err != nil {
		t.Fatal(err)
	}
	if len(mails) != 1 || mails[0].ID != "3" {
		t.Fatalf("mails = %+v", mails)
	}
	if len(failed) != 1 || failed[0].Kind != "gmail" {
		t.Fatalf("failed = %+v", failed)
	}
}

func TestInboxReportsAnAccountWhoseSyncFailed(t *testing.T) {
	g := twoAccounts()
	g.accounts[0]["sync_error"] = "needs re-authorization"
	_, failed, err := Inbox(context.Background(), g, fixedNow().Add(-time.Hour))
	if err != nil || len(failed) != 1 || failed[0].Kind != "gmail" {
		t.Fatalf("failed %+v, err %v", failed, err)
	}
}

type brokenCaller struct{}

func (brokenCaller) Call(context.Context, string, map[string]any) (string, error) {
	return "not json", nil
}

func TestInboxFailsClosedOnABadDateOrAnUnreadableAnswer(t *testing.T) {
	g := twoAccounts()
	g.inbox["a1"] = []map[string]any{{"id": "1", "account_id": "a1", "date": "yesterday", "from": map[string]any{"email": "x@y.it"}}}
	_, failed, err := Inbox(context.Background(), g, fixedNow().Add(-time.Hour))
	if err != nil || len(failed) != 1 {
		t.Fatalf("a bad date must fail the account: %+v, %v", failed, err)
	}
	if _, _, err := Inbox(context.Background(), brokenCaller{}, fixedNow()); err == nil {
		t.Fatal("an unreadable list_accounts must be an error, not an empty inbox")
	}
}

func TestInboxWithNoMailIsEmptyNotAnError(t *testing.T) {
	mails, failed, err := Inbox(context.Background(), twoAccounts(), fixedNow())
	if err != nil || len(mails) != 0 || len(failed) != 0 {
		t.Fatalf("%v %v %v", mails, failed, err)
	}
}

func TestFirstWroteToIsTheOldestMatchingRow(t *testing.T) {
	g := twoAccounts()
	older, newer := fixedNow().Add(-48*time.Hour), fixedNow()
	to := []map[string]any{{"email": "ada@x.it"}}
	g.sent = []map[string]any{
		{"id": "9", "account_id": "a1", "date": newer.Format(time.RFC3339), "to": to},
		{"id": "8", "account_id": "a1", "date": older.Format(time.RFC3339), "to": to},
	}
	first, err := FirstWroteTo(context.Background(), g, "Ada <ADA@x.it>")
	if err != nil || !first.Equal(older) {
		t.Fatalf("first %v, err %v", first, err)
	}
	first, err = FirstWroteTo(context.Background(), g, "grace@x.it")
	if err != nil || !first.IsZero() {
		t.Fatalf("a substring hit is not a match: %v, err %v", first, err)
	}
	if _, err := FirstWroteTo(context.Background(), g, "  "); err == nil {
		t.Fatal("an empty address must be an error")
	}
	g.folders = g.folders[:2]
	if _, err := FirstWroteTo(context.Background(), g, "ada@x.it"); err == nil {
		t.Fatal("no Sent folder must be an error, not none")
	}
}

func TestTaggedListsByTag(t *testing.T) {
	now := fixedNow()
	g := twoAccounts()
	g.all = []map[string]any{
		row("1", "a1", "ada@x.it", now.Add(-time.Hour), "Important"),
		row("2", "a1", "bob@x.it", now.Add(-2*time.Hour), "other"),
		row("3", "a2", "eve@x.it", now.Add(-3*time.Hour), "important"),
		row("4", "a2", "old@x.it", now.Add(-30*24*time.Hour), "important"),
	}
	got, err := Tagged(context.Background(), g, "IMPORTANT", now.Add(-48*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "1" || got[1].ID != "3" || !got[0].Inbox {
		t.Fatalf("got %+v", got)
	}
	g.all = []map[string]any{{"id": "1", "date": "nope", "tags": []string{"important"}}}
	if _, err := Tagged(context.Background(), g, "important", now.Add(-time.Hour), now); err == nil {
		t.Fatal("a bad date on a tagged row must be an error")
	}
}
