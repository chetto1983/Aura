package mailalert

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"
)

type fakeCRM struct {
	known map[string][2]bool
	err   error
	seen  []string
}

func (f *fakeCRM) Lookup(_ context.Context, address string) (bool, bool, error) {
	f.seen = append(f.seen, address)
	if f.err != nil {
		return false, false, f.err
	}
	v := f.known[address]
	return v[0], v[1], nil
}

func TestGatherMatchesCRMOnBareAddress(t *testing.T) {
	crm := &fakeCRM{known: map[string][2]bool{"ada@x.it": {true, true}}}
	x, err := NewGatherer(twoAccounts(), crm).Gather(context.Background(), Mail{Account: "a1", ID: "1", From: "Ada <ADA@x.it>"})
	if err != nil || !x.InCRM || !x.OpenDeal {
		t.Fatalf("ctx %+v, err %v", x, err)
	}
}

func TestGatherOwnThreadFromSentRows(t *testing.T) {
	g := twoAccounts()
	g.folders = append(g.folders, map[string]any{"id": "a2-sent", "account_id": "a2", "role": "sent"})
	g.sentFolders = map[string][]map[string]any{
		"a1-sent": {{"id": "9", "account_id": "a1", "folder_id": "a1-sent", "thread_id": "t-1", "date": fixedNow().Format(time.RFC3339)}},
		"a2-sent": {{"id": "8", "account_id": "a2", "folder_id": "a2-sent", "thread_id": "t-2", "date": fixedNow().Format(time.RFC3339)}},
	}
	g.sent = []map[string]any{}
	crm := &fakeCRM{}
	gr := NewGatherer(g, crm)
	later := fixedNow().Add(time.Hour)
	for _, c := range []struct {
		m    Mail
		want bool
	}{
		{Mail{Account: "a1", ID: "1", From: "x@y.it", ThreadID: "t-1", Received: later}, true},
		{Mail{Account: "a1", ID: "2", From: "x@y.it", ThreadID: "t-2", Received: later}, false},
		{Mail{Account: "a2", ID: "3", From: "x@y.it", ThreadID: "t-1", Received: later}, false},
		{Mail{Account: "a1", ID: "4", From: "x@y.it"}, false},
	} {
		x, err := gr.Gather(context.Background(), c.m)
		if err != nil || x.OwnThread != c.want {
			t.Fatalf("%+v: ctx %+v, err %v", c.m, x, err)
		}
	}
}

func TestInboxMarksListMailBulk(t *testing.T) {
	g := twoAccounts()
	r := row("1", "a1", "news@x.it", fixedNow())
	r["list_id"] = "<news.x.it>"
	g.inbox["a1"] = []map[string]any{r}
	mails, _, err := Inbox(context.Background(), g, fixedNow().Add(-time.Hour*48))
	if err != nil || len(mails) != 1 || !mails[0].Bulk {
		t.Fatalf("mails %+v, err %v", mails, err)
	}
}

// A Sent row dated at Go's zero time would read as written to before every mail: the read fails
// closed instead, and the mail's context is an error, never a "wrote before".
func TestGatherRefusesAZeroDate(t *testing.T) {
	g := twoAccounts()
	g.sent = []map[string]any{{"id": "9", "account_id": "a1", "date": time.Time{}.Format(time.RFC3339), "to": []map[string]any{{"email": "x@y.it"}}}}
	x, err := NewGatherer(g, &fakeCRM{}).Gather(context.Background(), Mail{Account: "a1", ID: "1", From: "x@y.it", Received: fixedNow()})
	if err == nil || x.WroteBefore {
		t.Fatalf("ctx %+v, err %v", x, err)
	}
	g.inbox["a1"] = []map[string]any{{"id": "1", "account_id": "a1", "from": map[string]any{"email": "x@y.it"}}}
	if mails, failed, err := Inbox(context.Background(), g, time.Time{}); err != nil || len(failed) != 0 || len(mails) != 0 {
		t.Fatalf("an inbox row with no date is skipped, never read (m6): %v %v %v", mails, failed, err)
	}
}

func TestGathererCachesAFailedSentSearch(t *testing.T) {
	g := twoAccounts()
	g.failSearch = true
	counter := &countingCaller{Caller: g, calls: map[string]int{}}
	gr := NewGatherer(counter, &fakeCRM{})
	for range 3 {
		if _, err := gr.Gather(context.Background(), Mail{Account: "a1", ID: "1", From: "x@y.it", Received: fixedNow()}); err == nil {
			t.Fatal("a failing Sent search must be an error")
		}
	}
	// One search, made once more after its failure (call), and never again for the other mails.
	if counter.calls["search_messages"] != 2 {
		t.Fatalf("calls %v", counter.calls)
	}
}

func TestGatherFailsClosed(t *testing.T) {
	g := twoAccounts()
	g.sent = []map[string]any{}
	m := Mail{Account: "a1", ID: "1", From: "x@y.it"}
	if _, err := NewGatherer(g, &fakeCRM{err: errors.New("crm down")}).Gather(context.Background(), m); err == nil {
		t.Fatal("a failing CRM must be an error")
	}
	g.failSearch = true
	if _, err := NewGatherer(g, &fakeCRM{}).Gather(context.Background(), m); err == nil {
		t.Fatal("a failing Sent search must be an error")
	}
}

type crmFake struct {
	answers map[string]string
	fail    bool
}

func (c crmFake) Call(_ context.Context, tool string, args map[string]any) (string, error) {
	if tool != "search" || c.fail {
		return "", errors.New("down for ada@secret.test")
	}
	return c.answers[args["query"].(string)], nil
}

func TestCRMSearcherReadsPeopleAndDeals(t *testing.T) {
	s := CRMSearcher{Caller: crmFake{answers: map[string]string{
		"ada@x.it":    `{"results":[{"type":"person","title":"Ada","subtitle":"Acme"}]}`,
		"Acme":        `{"results":[{"type":"company","title":"Acme"},{"type":"opportunity","title":"Order","subtitle":"Acme"}]}`,
		"bob@x.it":    `{"results":[{"type":"person","title":"Bob","subtitle":"Beta"}]}`,
		"Beta":        `{"results":[{"type":"opportunity","title":"Other","subtitle":"Gamma"}]}`,
		"nobody@x.it": `{"results":[]}`,
	}}}
	for address, want := range map[string][2]bool{"ada@x.it": {true, true}, "bob@x.it": {true, false}, "nobody@x.it": {false, false}} {
		in, deal, err := s.Lookup(context.Background(), address)
		if err != nil || in != want[0] || deal != want[1] {
			t.Fatalf("%s: %v %v %v", address, in, deal, err)
		}
	}
	_, _, err := CRMSearcher{Caller: crmFake{fail: true}}.Lookup(context.Background(), "ada@x.it")
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestGatherCountsOnlySentRowsOlderThanTheMail(t *testing.T) {
	g := twoAccounts()
	sentAt := fixedNow()
	g.sentFolders = map[string][]map[string]any{
		"a1-sent": {{"id": "9", "account_id": "a1", "folder_id": "a1-sent", "thread_id": "t-1", "date": sentAt.Format(time.RFC3339)}},
	}
	g.sent = []map[string]any{{"id": "9", "account_id": "a1", "date": sentAt.Format(time.RFC3339), "to": []map[string]any{{"email": "x@y.it"}}}}
	for _, c := range []struct {
		received time.Time
		want     bool
	}{{sentAt.Add(-time.Hour), false}, {sentAt, false}, {sentAt.Add(time.Hour), true}} {
		x, err := NewGatherer(g, &fakeCRM{}).Gather(context.Background(), Mail{Account: "a1", ID: "1", From: "x@y.it", ThreadID: "t-1", Received: c.received})
		if err != nil || x.OwnThread != c.want || x.WroteBefore != c.want {
			t.Fatalf("received %v: ctx %+v, err %v", c.received, x, err)
		}
	}
}

func TestGatherEmptyFromIsAnError(t *testing.T) {
	crm := &fakeCRM{}
	if _, err := NewGatherer(twoAccounts(), crm).Gather(context.Background(), Mail{Account: "a1", ID: "1", From: " "}); err == nil || len(crm.seen) != 0 {
		t.Fatalf("err %v, crm asked %v", err, crm.seen)
	}
}

type countingCaller struct {
	gofermail.Caller
	calls map[string]int
}

func (c *countingCaller) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	c.calls[tool]++
	return c.Caller.Call(ctx, tool, args)
}

func TestGathererAsksOncePerSenderAndOncePerFailingAccount(t *testing.T) {
	g := twoAccounts()
	g.sent = []map[string]any{}
	g.sentFolders = map[string][]map[string]any{"a1-sent": {{"id": "9", "date": "not a date", "thread_id": "t"}}}
	counter := &countingCaller{Caller: g, calls: map[string]int{}}
	crm := &fakeCRM{}
	gr := NewGatherer(counter, crm)
	for range 3 {
		_, err := gr.Gather(context.Background(), Mail{Account: "a1", ID: "1", From: "x@y.it", ThreadID: "t", Received: fixedNow()})
		if err == nil {
			t.Fatal("an unreadable Sent folder must be an error")
		}
	}
	if counter.calls["list_messages"] != 1 || len(crm.seen) != 1 || counter.calls["search_messages"] != 1 {
		t.Fatalf("calls %v, crm %v", counter.calls, crm.seen)
	}
}
