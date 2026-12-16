package mailalert

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

func manyMails(now time.Time, n int) []map[string]any {
	rows := make([]map[string]any, n)
	for i := range rows {
		rows[i] = row(strconv.Itoa(i+1), "a1", "x@y.it", now.Add(-time.Duration(i+1)*time.Hour))
	}
	return rows
}

func TestProbeWindowHoldsTheLast200(t *testing.T) {
	noSettle(t)
	now := fixedNow()
	g := twoAccounts()
	g.inbox["a1"] = manyMails(now, 250)
	p, err := RunProbe(context.Background(), g, now, 200)
	if err != nil {
		t.Fatal(err)
	}
	if p.WindowMails != 200 || p.Accounts != 2 {
		t.Fatalf("probe = %+v", p)
	}
	if want := now.Add(-200 * time.Hour); !p.WindowFrom.Equal(want) {
		t.Fatalf("WindowFrom = %v, want %v", p.WindowFrom, want)
	}
	if want := now.Add(-time.Hour); !p.WindowTo.Equal(want) {
		t.Fatalf("WindowTo = %v, want %v", p.WindowTo, want)
	}
	if p.Inbox2d != 48 || !p.StableIDs || g.syncs != 1 {
		t.Fatalf("inbox2d %d, stable %v, syncs %d", p.Inbox2d, p.StableIDs, g.syncs)
	}
}

func TestProbeBoundaryWindows(t *testing.T) {
	noSettle(t)
	now := fixedNow()
	for _, n := range []int{0, 200} {
		g := twoAccounts()
		g.inbox["a1"] = manyMails(now, n)
		p, err := RunProbe(context.Background(), g, now, 200)
		if err != nil || p.WindowMails != n {
			t.Fatalf("n=%d: %+v, %v", n, p, err)
		}
		if n == 0 && (p.StableIDs || !p.WindowFrom.IsZero()) {
			t.Fatalf("an empty window proves nothing: %+v", p)
		}
	}
	if _, err := RunProbe(context.Background(), twoAccounts(), now, 0); err == nil {
		t.Fatal("a zero window must be an error")
	}
}

func TestProbeSignalsAndFailingKinds(t *testing.T) {
	noSettle(t)
	now := fixedNow()
	g := twoAccounts()
	g.inbox["a1"] = []map[string]any{
		row("1", "a1", "ada@x.it", now.Add(-time.Hour), "important"),
		row("2", "a1", "bob@x.it", now.Add(-2*time.Hour)),
	}
	g.failList = map[string]bool{"a2": true}
	g.all = g.inbox["a1"]
	g.read = map[string]map[string]any{
		"1": {"id": "1", "in_reply_to": "<p@x>", "internet_message_id": "<m@x>", "format": "text", "body": ""},
		"2": {"id": "2", "format": "text", "body": ""},
	}
	g.sent = []map[string]any{}
	p, err := RunProbe(context.Background(), g, now, 200)
	if err != nil {
		t.Fatal(err)
	}
	if !p.HasThreadID || p.HasBulk || !p.TagFilter {
		t.Fatalf("probe = %+v", p)
	}
	if p.SentSearch {
		t.Fatal("account a2 has no Sent folder, so the Sent search cannot be claimed")
	}
	if len(p.Failing) != 1 || p.Failing[0] != "outlook x1" {
		t.Fatalf("failing = %v", p.Failing)
	}
}

type renumbering struct{ *fakeGofer }

func (r *renumbering) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	if tool == "sync_accounts" {
		for _, m := range r.inbox["a1"] {
			m["id"] = "re-" + m["id"].(string)
		}
	}
	return r.fakeGofer.Call(ctx, tool, args)
}

func TestProbeStableIDsFalseWhenAnIdMoves(t *testing.T) {
	noSettle(t)
	now := fixedNow()
	g := twoAccounts()
	g.inbox["a1"] = manyMails(now, 5)
	p, err := RunProbe(context.Background(), &renumbering{fakeGofer: g}, now, 200)
	if err != nil || p.StableIDs {
		t.Fatalf("ids changed across the sync but StableIDs = %v, err %v", p.StableIDs, err)
	}
}

func TestProbeTextHoldsNoMail(t *testing.T) {
	p := Probe{Accounts: 2, WindowMails: 3, Failing: []string{"gmail x2"}, WindowFrom: fixedNow()}
	var b strings.Builder
	p.WriteText(&b)
	for _, want := range []string{"accounts: 2", "window_from: 2026-12-16", "window_to: none", "tagged_rows: 0", "failing: gmail x2"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("missing %q in %q", want, b.String())
		}
	}
}

func TestProbeCountsTaggedRows(t *testing.T) {
	noSettle(t)
	now := fixedNow()
	g := twoAccounts()
	g.inbox["a1"] = []map[string]any{row("1", "a1", "ada@x.it", now.Add(-time.Hour)), row("2", "a1", "bob@x.it", now.Add(-2*time.Hour), "important")}
	g.all = g.inbox["a1"]
	p, err := RunProbe(context.Background(), g, now, 200)
	if err != nil || p.TaggedRows != 1 || !p.TagFilter {
		t.Fatalf("probe %+v, err %v", p, err)
	}
}

func TestProbeSentSearchSkipsAccountsWithoutInbox(t *testing.T) {
	noSettle(t)
	g := twoAccounts()
	g.accounts = []map[string]any{account("a1", "gmail"), account("a2", "outlook"), account("local", "local")}
	g.folders = []map[string]any{
		{"id": "a1-inbox", "account_id": "a1", "role": "inbox"}, {"id": "a1-sent", "account_id": "a1", "role": "sent"},
		{"id": "a2-inbox", "account_id": "a2", "role": "inbox"}, {"id": "a2-sent", "account_id": "a2", "role": "sent"},
	}
	g.sent = []map[string]any{}
	ok, err := sentSearches(context.Background(), g)
	if err != nil || !ok {
		t.Fatalf("sentSearches = %v, %v", ok, err)
	}
}

func TestProbeSamplesAcrossTheWindow(t *testing.T) {
	noSettle(t)
	now := fixedNow()
	g := twoAccounts()
	g.inbox["a1"] = manyMails(now, 200)
	g.read = map[string]map[string]any{"141": {"id": "141", "in_reply_to": "<p@x>", "format": "text", "body": ""}}
	p, err := RunProbe(context.Background(), g, now, 200)
	if err != nil || !p.HasThreadID {
		t.Fatalf("probe %+v, err %v", p, err)
	}
}

func TestProbeCountsReadFailuresAndGoesOn(t *testing.T) {
	noSettle(t)
	now := fixedNow()
	g := twoAccounts()
	g.inbox["a1"] = manyMails(now, 3)
	g.failRead = true
	p, err := RunProbe(context.Background(), g, now, 200)
	if err != nil || p.SampleFailures != 3 || !p.StableIDs {
		t.Fatalf("probe %+v, err %v", p, err)
	}
}

func TestProbeSentSearchErrorSurfaces(t *testing.T) {
	noSettle(t)
	now := fixedNow()
	g := twoAccounts()
	g.accounts = g.accounts[:1]
	g.folders = append(g.folders, map[string]any{"id": "x", "account_id": "a1", "role": "sent"})
	g.failSearch = true
	_, err := RunProbe(context.Background(), g, now, 200)
	if err == nil || strings.Contains(err.Error(), "search down") || !strings.Contains(err.Error(), "search_messages") {
		t.Fatalf("err = %v", err)
	}
}

func TestProbeErrorTextHoldsNoServerMessage(t *testing.T) {
	g := twoAccounts()
	g.inbox["a1"] = manyMails(fixedNow(), 1)
	_, err := RunProbe(context.Background(), failingList{g}, fixedNow(), 200)
	if err == nil || strings.Contains(err.Error(), "ada@secret.test") {
		t.Fatalf("err = %v", err)
	}
}

type failingList struct{ *fakeGofer }

func (f failingList) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	if tool == "list_accounts" {
		return "", errors.New("denied for ada@secret.test")
	}
	return f.fakeGofer.Call(ctx, tool, args)
}

type cancelOnSync struct {
	*fakeGofer
	cancel context.CancelFunc
}

func (c cancelOnSync) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	if tool == "sync_accounts" {
		c.cancel()
	}
	return c.fakeGofer.Call(ctx, tool, args)
}

func TestProbeStopsWhenTheContextEndsDuringTheSyncWait(t *testing.T) {
	old := syncSettle
	syncSettle = time.Hour
	t.Cleanup(func() { syncSettle = old })
	g := twoAccounts()
	g.inbox["a1"] = manyMails(fixedNow(), 2)
	ctx, cancel := context.WithCancel(context.Background())
	_, err := RunProbe(ctx, cancelOnSync{g, cancel}, fixedNow(), 200)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestKindsCountsPerProvider(t *testing.T) {
	got := kinds([]AccountError{{Kind: "gmail"}, {Kind: "outlook"}, {Kind: "gmail"}}, []AccountError{{Kind: "gmail"}})
	if len(got) != 2 || got[0] != "gmail x2" || got[1] != "outlook x1" {
		t.Fatalf("kinds = %v", got)
	}
}
