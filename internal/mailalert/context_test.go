package mailalert

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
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
	x, err := Gather(context.Background(), twoAccounts(), crm, Mail{Account: "a1", ID: "1", From: "Ada <ADA@x.it>"})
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
	for _, c := range []struct {
		m    Mail
		want bool
	}{
		{Mail{Account: "a1", ID: "1", From: "x@y.it", ThreadID: "t-1"}, true},
		{Mail{Account: "a1", ID: "2", From: "x@y.it", ThreadID: "t-2"}, false},
		{Mail{Account: "a2", ID: "3", From: "x@y.it", ThreadID: "t-1"}, false},
		{Mail{Account: "a1", ID: "4", From: "x@y.it"}, false},
	} {
		x, err := gr.Gather(context.Background(), c.m)
		if err != nil || x.OwnThread != c.want {
			t.Fatalf("%+v: ctx %+v, err %v", c.m, x, err)
		}
	}
}

func TestGatherListIsContextNotSkip(t *testing.T) {
	g := twoAccounts()
	g.sent = []map[string]any{}
	r := row("1", "a1", "news@x.it", fixedNow())
	r["list_id"] = "<news.x.it>"
	g.inbox["a1"] = []map[string]any{r}
	mails, _, err := Inbox(context.Background(), g, fixedNow().Add(-time.Hour*48))
	if err != nil || len(mails) != 1 || !mails[0].Bulk {
		t.Fatalf("mails %+v, err %v", mails, err)
	}
	x, err := Gather(context.Background(), g, &fakeCRM{}, mails[0])
	if err != nil || !x.List {
		t.Fatalf("ctx %+v, err %v", x, err)
	}
}

func TestGatherFailsClosed(t *testing.T) {
	g := twoAccounts()
	g.sent = []map[string]any{}
	m := Mail{Account: "a1", ID: "1", From: "x@y.it"}
	if _, err := Gather(context.Background(), g, &fakeCRM{err: errors.New("crm down")}, m); err == nil {
		t.Fatal("a failing CRM must be an error")
	}
	g.failSearch = true
	if _, err := Gather(context.Background(), g, &fakeCRM{}, m); err == nil {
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
