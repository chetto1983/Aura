package mailalert

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"
)

func TestF05WeighsPrecision(t *testing.T) {
	precise := Score{TP: 8, FP: 2, FN: 8}
	recalling := Score{TP: 8, FP: 8, FN: 2}
	if precise.F05() <= recalling.F05() {
		t.Fatalf("F0.5 %.3f must beat %.3f", precise.F05(), recalling.F05())
	}
	if (Score{}).F05() != 0 || (Score{TN: 5}).Precision() != 0 {
		t.Fatal("an empty score is zero, not NaN")
	}
}

func TestSplitKeepsYesesInBothHalves(t *testing.T) {
	var items []Marked
	for i := range 200 {
		items = append(items, Marked{Mail: Mail{ID: strconv.Itoa(i)}, Yes: i < 10})
	}
	tune, test := Split(items, 1)
	count := func(h []Marked) (n int) {
		for _, m := range h {
			if m.Yes {
				n++
			}
		}
		return
	}
	if count(tune) != 5 || count(test) != 5 || len(tune)+len(test) != 200 {
		t.Fatalf("tune %d/%d, test %d/%d", count(tune), len(tune), count(test), len(test))
	}
	again, _ := Split(items, 1)
	if again[0].Mail.ID != tune[0].Mail.ID {
		t.Fatal("the same seed must split the same way")
	}
}

func measureWorld(now time.Time) *fakeGofer {
	g := twoAccounts()
	g.sent = []map[string]any{}
	g.inbox["a1"] = []map[string]any{
		row("1", "a1", "ada@x.it", now.Add(-time.Hour), "avviso"),
		row("2", "a1", "bob@x.it", now.Add(-2*time.Hour)),
		row("3", "a1", "cy@x.it", now.Add(-3*time.Hour), "avviso"),
		row("4", "a1", "di@x.it", now.Add(-4*time.Hour)),
	}
	g.inbox["a1"][1]["list_id"] = "<l>"
	g.inbox["a2"] = []map[string]any{}
	g.all = append(append([]map[string]any{}, g.inbox["a1"]...),
		row("99", "a1", "gone@x.it", now.Add(-5*time.Hour), "avviso"))
	g.all[4]["folder_id"] = "a1-archive"
	return g
}

func lastDay(now time.Time) Request {
	return Request{Tag: "avviso", From: now.Add(-24 * time.Hour), To: now}
}

func TestMeasureCountsGoneMailApart(t *testing.T) {
	now := fixedNow()
	crm := &fakeCRM{known: map[string][2]bool{"ada@x.it": {true, false}}}
	r, err := Measure(context.Background(), measureWorld(now), crm, lastDay(now))
	if err != nil {
		t.Fatal(err)
	}
	if r.Scored.Yes != 2 || r.Scored.No != 1 || r.Gone != 1 || r.ListSkipped.No != 1 || r.ListSkipped.Yes != 0 || r.ArmsYes.InCRM != 1 || r.ArmsNo.InCRM != 0 {
		t.Fatalf("report %+v", r)
	}
	if got := r.Baseline.TP + r.Baseline.FP + r.Baseline.FN + r.Baseline.TN; got != r.Test || r.Tune+r.Test != 3 {
		t.Fatalf("report %+v", r)
	}
}

func TestMeasureSkipsListMailBeforeEveryArm(t *testing.T) {
	now := fixedNow()
	g := modelWorld(now, 6)
	g.inbox["a1"][0]["list_id"] = "<news.x.it>"
	g.inbox["a1"][1]["list_id"] = "<news.x.it>"
	crm := &fakeCRM{}
	d := &fakeDecider{}
	req := lastDay(now)
	req.Decide = d.decide
	r, err := Measure(context.Background(), g, crm, req)
	if err != nil {
		t.Fatal(err)
	}
	if r.ListSkipped.Yes != 1 || r.ListSkipped.No != 1 || r.Scored.Yes+r.Scored.No != 4 || r.Tune+r.Test != 4 {
		t.Fatalf("report %+v", r)
	}
	for _, address := range crm.seen {
		if address == "p0@x.it" || address == "p1@x.it" {
			t.Fatalf("a list sender reached the CRM: %v", crm.seen)
		}
	}
	for _, state := range d.states {
		if strings.Contains(state, "subject-0 ") || strings.Contains(state, "subject-1 ") {
			t.Fatalf("a list mail reached the model: %q", state)
		}
	}
}

func TestMeasureCountsReadFailuresApart(t *testing.T) {
	now := fixedNow()
	g := modelWorld(now, 4)
	g.failRead = true
	d := &fakeDecider{}
	req := lastDay(now)
	req.Decide = d.decide
	r, err := Measure(context.Background(), g, &fakeCRM{}, req)
	if err != nil || r.ReadErrors.Yes != 2 || r.ReadErrors.No != 2 || r.Tune+r.Test != 0 || d.calls != 0 {
		t.Fatalf("report %+v, calls %d, err %v", r, d.calls, err)
	}
	baselineOnly, err := Measure(context.Background(), g, &fakeCRM{}, lastDay(now))
	if err != nil || baselineOnly.ReadErrors.Yes+baselineOnly.ReadErrors.No != 0 || baselineOnly.Tune+baselineOnly.Test != 4 {
		t.Fatalf("without the model no text is read: %+v, %v", baselineOnly, err)
	}
}

func TestMeasureEdges(t *testing.T) {
	now := fixedNow()
	window := func(g *fakeGofer) (Report, error) {
		return Measure(context.Background(), g, &fakeCRM{}, lastDay(now))
	}
	empty := twoAccounts()
	r, err := window(empty)
	if err != nil || r.Scored.Yes+r.Scored.No+r.Gone != 0 || r.Test != 0 {
		t.Fatalf("empty window: %+v, %v", r, err)
	}
	var out strings.Builder
	r.WriteText(&out)
	if !strings.Contains(out.String(), "baseline_stopped: empty_window\n") || strings.Contains(out.String(), "baseline_f05") {
		t.Fatalf("an empty window prints a score: %s", out.String())
	}
	noYes := measureWorld(now)
	for _, m := range noYes.all {
		delete(m, "tags")
	}
	if r, err := window(noYes); err != nil || r.Scored.Yes != 0 || r.Baseline.F05() != 0 {
		t.Fatalf("no yes: %+v, %v", r, err)
	}
	failing := measureWorld(now)
	failing.failList = map[string]bool{"a1": true, "a2": true}
	if _, err := window(failing); err == nil || strings.Contains(err.Error(), "example") {
		t.Fatalf("every account failing: %v", err)
	}
	crmDown := measureWorld(now)
	r, err = Measure(context.Background(), crmDown, &fakeCRM{err: context.DeadlineExceeded}, lastDay(now))
	if err != nil || r.ContextErrors.Yes != 2 || r.ContextErrors.No != 1 || r.Scored.Yes+r.Scored.No != 0 {
		t.Fatalf("crm down: %+v, %v", r, err)
	}
}

func TestSplitOddCounts(t *testing.T) {
	one := []Marked{{Yes: true}, {}, {}, {}}
	tune, test := Split(one, 1)
	yes := func(h []Marked) (n int) {
		for _, m := range h {
			if m.Yes {
				n++
			}
		}
		return
	}
	if len(tune) != 1 || len(test) != 3 || yes(tune) != 0 || yes(test) != 1 {
		t.Fatalf("tune %d/%d, test %d/%d", yes(tune), len(tune), yes(test), len(test))
	}
	if tune, test = Split(nil, 1); len(tune)+len(test) != 0 {
		t.Fatal("nothing splits to nothing")
	}
}

type failingFor struct {
	*fakeGofer
	address string
}

func (f failingFor) Lookup(_ context.Context, address string) (bool, bool, error) {
	if address == f.address {
		return false, false, context.DeadlineExceeded
	}
	return false, false, nil
}

func TestMeasurePartialContextFailureCountsOnlyThatMail(t *testing.T) {
	now := fixedNow()
	g := measureWorld(now)
	r, err := Measure(context.Background(), g, failingFor{g, "ada@x.it"}, lastDay(now))
	if err != nil || r.ContextErrors.Yes != 1 || r.ContextErrors.No != 0 || r.Scored.Yes != 1 || r.Scored.No != 1 || r.Gone != 1 {
		t.Fatalf("report %+v, err %v", r, err)
	}
}

type boundSpy struct {
	gofermail.Caller
	before []any
}

func (b *boundSpy) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	if tool == "list_messages" && args["folder_id"] == "inbox" {
		b.before = append(b.before, args["before"])
	}
	return b.Caller.Call(ctx, tool, args)
}

func TestMeasureBoundsTheInboxReadAbove(t *testing.T) {
	now := fixedNow()
	spy := &boundSpy{Caller: measureWorld(now)}
	req := Request{Tag: "avviso", From: now.Add(-72 * time.Hour), To: now.Add(-48 * time.Hour)}
	if _, err := Measure(context.Background(), spy, &fakeCRM{}, req); err != nil {
		t.Fatal(err)
	}
	if len(spy.before) == 0 || spy.before[0] != "2026-12-15" {
		t.Fatalf("before = %v", spy.before)
	}
}
