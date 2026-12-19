package mailalert

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"
)

const tickOwner = "11111111-1111-1111-1111-111111111111"

// fakeLedger keeps rows as the Postgres ledger does: a settled row is never rewritten, an unjudged
// one is not settled, and a write on a context that ended fails. It knows tickWorld's two accounts,
// as a switch-on would have left it. calls is the day's decision calls since the midnight
// callsDay, counted as Postgres counts them, and takes the day of each call asked for.
type fakeLedger struct {
	rows       map[Key]Row
	known      map[string]bool
	tagged     map[Key]bool
	feedback   map[Key]string
	records    int
	pruned     []time.Time
	marked     [][]Key
	calls      int
	callsDay   time.Time
	takes      []time.Time
	failRecord error
	failSeen   error
	failLearn  error
	failPool   error
	failTake   error
	failFail   error
	// failFailAccounts fails the noting of the accounts that cannot be read.
	failFailAccounts error
	failScored       error
	// refs are the refs Postgres would have given the rows written, from 1; settledFirst are rows
	// another tick settles just before this one writes.
	refs         map[Key]int64
	settledFirst []Row
	// failing is when the run of failures began, alarmed whether its alarm was told, accounts the
	// accounts that cannot be read, deferred the retry times the tag pass was given.
	failing  time.Time
	alarmed  bool
	accounts accountState
	deferred []time.Time
}

func newFakeLedger() *fakeLedger {
	return &fakeLedger{
		rows: map[Key]Row{}, known: map[string]bool{"a1": true, "a2": true},
		tagged: map[Key]bool{}, feedback: map[Key]string{}, refs: map[Key]int64{},
	}
}

func (f *fakeLedger) Pool(_ context.Context, identityID string, since time.Time) ([]Marked, error) {
	if identityID != tickOwner {
		return nil, errors.New("another identity's ledger")
	}
	if f.failPool != nil {
		return nil, f.failPool
	}
	var out []Marked
	for k, r := range f.rows {
		if r.Received.Before(since) {
			continue
		}
		if it, ok := poolEntry(r, f.tagged[k], f.feedback[k]); ok {
			out = append(out, it)
		}
	}
	return out, nil
}

func (f *fakeLedger) TakeModelCall(_ context.Context, identityID string, day time.Time) (bool, error) {
	if identityID != tickOwner {
		return false, errors.New("another identity's ledger")
	}
	f.takes = append(f.takes, day)
	if f.failTake != nil {
		return false, f.failTake
	}
	if f.callsDay.Before(day) {
		f.callsDay, f.calls = day, 0
	}
	if f.calls >= dailyModelCalls {
		return false, nil
	}
	f.calls++
	return true, nil
}

func (f *fakeLedger) MarkTagged(_ context.Context, identityID string, keys []Key) error {
	if identityID != tickOwner {
		return errors.New("another identity's ledger")
	}
	f.marked = append(f.marked, keys)
	f.tagged = map[Key]bool{}
	for _, k := range keys {
		if _, ok := f.rows[k]; ok {
			f.tagged[k] = true
		}
	}
	return nil
}

func (f *fakeLedger) DropUnjudged(_ context.Context, identityID string, before time.Time) (int, error) {
	if identityID != tickOwner {
		return 0, errors.New("another identity's ledger")
	}
	n := 0
	for k, r := range f.rows {
		if r.Verdict == VerdictUnjudged && r.Received.Before(before) {
			r.Verdict = VerdictDropped
			f.rows[k] = r
			n++
		}
	}
	return n, nil
}

func (f *fakeLedger) Known(_ context.Context, identityID string) (map[string]bool, error) {
	if identityID != tickOwner {
		return nil, errors.New("another identity's ledger")
	}
	return maps.Clone(f.known), nil
}

func (f *fakeLedger) Learn(_ context.Context, identityID string, accounts []string) error {
	if identityID != tickOwner {
		return errors.New("another identity's ledger")
	}
	if f.failLearn != nil {
		return f.failLearn
	}
	for _, a := range accounts {
		f.known[a] = true
	}
	return nil
}

func (f *fakeLedger) Seen(_ context.Context, identityID string, keys []Key) (map[Key]bool, error) {
	if identityID != tickOwner {
		return nil, errors.New("another identity's ledger")
	}
	if f.failSeen != nil {
		return nil, f.failSeen
	}
	out := map[Key]bool{}
	for _, k := range keys {
		if r, ok := f.rows[k]; ok && r.Verdict != VerdictUnjudged {
			out[k] = true
		}
	}
	return out, nil
}

func (f *fakeLedger) Record(ctx context.Context, identityID string, rows []Row) (map[Key]int64, error) {
	if identityID != tickOwner {
		return nil, errors.New("another identity's ledger")
	}
	if f.failRecord != nil {
		return nil, f.failRecord
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, r := range f.settledFirst {
		f.rows[r.Key] = r
	}
	f.records++
	written := map[Key]int64{}
	for _, r := range rows {
		if old, ok := f.rows[r.Key]; ok && old.Verdict != VerdictUnjudged {
			continue
		}
		f.rows[r.Key] = r
		if _, ok := f.refs[r.Key]; !ok {
			f.refs[r.Key] = int64(len(f.refs) + 1)
		}
		written[r.Key] = f.refs[r.Key]
	}
	return written, nil
}

// Scored marks as the store does: a probability, and the pool's mark.
func (f *fakeLedger) Scored(_ context.Context, identityID string, since time.Time) ([]Scored, error) {
	if identityID != tickOwner {
		return nil, errors.New("another identity's ledger")
	}
	if f.failScored != nil {
		return nil, f.failScored
	}
	var out []Scored
	for k, r := range f.rows {
		if r.Probability == nil || r.Received.Before(since) {
			continue
		}
		if s, ok := scoredPoint(*r.Probability, r.Verdict, f.tagged[k], f.feedback[k]); ok {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeLedger) Prune(_ context.Context, _ string, before time.Time) error {
	f.pruned = append(f.pruned, before)
	for k, r := range f.rows {
		if r.Received.Before(before) {
			delete(f.rows, k)
		}
	}
	return nil
}

func (f *fakeLedger) verdicts() map[string]Verdict {
	out := map[string]Verdict{}
	for k, r := range f.rows {
		out[k.MessageID] = r.Verdict
	}
	return out
}

// tickWorld is one gmail account whose inbox holds the given rows; bob@x.it is someone the person
// wrote to a month ago, and read_message answers for every id with a subject of its own.
func tickWorld(now time.Time, inbox ...map[string]any) *fakeGofer {
	g := twoAccounts()
	g.inbox["a1"] = inbox
	g.inbox["a2"] = []map[string]any{}
	g.sent = []map[string]any{{
		"id": "s1", "account_id": "a1", "date": now.Add(-30 * 24 * time.Hour).Format(time.RFC3339),
		"to": []map[string]any{{"email": "bob@x.it"}},
	}}
	g.read = map[string]map[string]any{}
	for _, m := range inbox {
		id := m["id"].(string)
		g.read[id] = map[string]any{
			"id": id, "from": map[string]any{"name": "Bob Rossi", "email": m["from"].(map[string]any)["email"]},
			"subject": "Offerta " + id, "body": "Ciao, ti scrivo per l'offerta.",
		}
	}
	return g
}

func tickWatch(g *fakeGofer, crm *fakeCRM, ledger *fakeLedger, now time.Time) *Watch {
	return &Watch{Mail: g, CRM: crm, Ledger: ledger, Now: func() time.Time { return now }}
}

func TestTickAlertsOnTheBaseline(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)), row("2", "a1", "eve@y.it", now.Add(-3*time.Minute)))
	ledger := newFakeLedger()
	out, err := tickWatch(g, &fakeCRM{}, ledger, now).Tick(context.Background(), tickOwner)
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	want := "📬 Gmail · Bob Rossi <bob@x.it> — Offerta 1\nle hai già scritto"
	if out.Notice != want {
		t.Fatalf("notice = %q, want %q", out.Notice, want)
	}
	if got := ledger.verdicts(); got["1"] != VerdictAlerted || got["2"] != VerdictQuiet {
		t.Fatalf("verdicts = %v", got)
	}
	alerted := ledger.rows[Key{Account: "a1", MessageID: "1"}]
	if alerted.Reason != "le hai già scritto" || alerted.Text.Subject != "Offerta 1" || alerted.Probability != nil || alerted.Threshold != nil {
		t.Fatalf("alerted row = %+v", alerted)
	}
	if strings.Contains(out.Summary, "bob") || strings.Contains(out.Summary, "Offerta") ||
		out.Summary != "inbox=2 new=2 alerted=1 quiet=1 skipped_list=0 unjudged=0 asked=0 capped=0 dropped=0 failing=none" {
		t.Fatalf("summary = %q", out.Summary)
	}
}

func TestTickMarksNothingTwice(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)))
	ledger := newFakeLedger()
	crm := &fakeCRM{}
	ledger.rows[Key{Account: "a1", MessageID: "1"}] = Row{Account: "a1", MessageID: "1", Received: now.Add(-2 * time.Minute), Verdict: VerdictAlerted}
	out, err := tickWatch(g, crm, ledger, now).Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != "" {
		t.Fatalf("notice %q, err %v", out.Notice, err)
	}
	if g.calls["read_message"] != 0 || g.calls["search_messages"] != 0 || len(crm.seen) != 0 {
		t.Fatalf("a settled mail was judged again: calls %v, crm %v", g.calls, crm.seen)
	}
}

func TestTickSkipsListMailWithoutAsking(t *testing.T) {
	now := fixedNow()
	list := row("1", "a1", "bob@x.it", now.Add(-time.Minute))
	list["list_id"] = "<news.x.it>"
	g := tickWorld(now, list)
	ledger := newFakeLedger()
	crm := &fakeCRM{}
	out, err := tickWatch(g, crm, ledger, now).Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != "" {
		t.Fatalf("notice %q, err %v", out.Notice, err)
	}
	if ledger.verdicts()["1"] != VerdictSkippedList {
		t.Fatalf("verdicts = %v", ledger.verdicts())
	}
	if len(crm.seen) != 0 || g.calls["search_messages"] != 0 || g.calls["read_message"] != 0 || g.calls["list_folders"] != 0 {
		t.Fatalf("list mail was looked up: calls %v, crm %v", g.calls, crm.seen)
	}
}

// A mail exactly 48 hours old is still in the window; one older is not the switch's to settle.
func TestMarkSeenWritesTwoDaysWithoutAlerting(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now,
		row("1", "a1", "bob@x.it", now.Add(-time.Minute)),
		row("2", "a1", "bob@x.it", now.Add(-48*time.Hour)),
		row("3", "a1", "bob@x.it", now.Add(-48*time.Hour-time.Second)))
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	if err := w.MarkSeen(context.Background(), tickOwner); err != nil {
		t.Fatalf("MarkSeen: %v", err)
	}
	if got := ledger.verdicts(); len(got) != 2 || got["1"] != VerdictSeen || got["2"] != VerdictSeen {
		t.Fatalf("verdicts = %v", got)
	}
	out, err := w.Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != "" || g.calls["read_message"] != 0 {
		t.Fatalf("after the switch: notice %q, err %v, calls %v", out.Notice, err, g.calls)
	}
	// Switching on again settles nothing twice and rewrites no verdict.
	ledger.rows[Key{Account: "a1", MessageID: "1"}] = Row{Account: "a1", MessageID: "1", Received: now, Verdict: VerdictAlerted}
	if err := w.MarkSeen(context.Background(), tickOwner); err != nil || ledger.verdicts()["1"] != VerdictAlerted || len(ledger.rows) != 2 {
		t.Fatalf("second switch-on: %v, %v", err, ledger.verdicts())
	}
}

// A backlog the switch could not read would be alerted by the first tick that reads it.
func TestMarkSeenFailsWhenAnAccountCannotBeRead(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)))
	g.failList = map[string]bool{"a2": true}
	ledger := newFakeLedger()
	if err := tickWatch(g, &fakeCRM{}, ledger, now).MarkSeen(context.Background(), tickOwner); err == nil || ledger.records != 0 {
		t.Fatalf("err %v, records %d", err, ledger.records)
	}
	if err := tickWatch(g, &fakeCRM{}, ledger, now).MarkSeen(context.Background(), ""); err == nil {
		t.Fatal("a switch with no identity marked mail")
	}
}

func TestTickPrunesRowsOlderThanSixtyDays(t *testing.T) {
	now := fixedNow()
	ledger := newFakeLedger()
	old, kept := Key{Account: "a1", MessageID: "old"}, Key{Account: "a1", MessageID: "kept"}
	ledger.rows[old] = Row{Key: old, Received: now.Add(-61 * 24 * time.Hour), Verdict: VerdictQuiet}
	ledger.rows[kept] = Row{Key: kept, Received: now.Add(-59 * 24 * time.Hour), Verdict: VerdictQuiet}
	if _, err := tickWatch(tickWorld(now), &fakeCRM{}, ledger, now).Tick(context.Background(), tickOwner); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if len(ledger.pruned) != 1 || !ledger.pruned[0].Equal(now.Add(-60*24*time.Hour)) {
		t.Fatalf("pruned before %v", ledger.pruned)
	}
	if _, gone := ledger.rows[old]; gone {
		t.Fatal("a row older than sixty days stayed")
	}
	if _, ok := ledger.rows[kept]; !ok {
		t.Fatal("a row younger than sixty days went")
	}
}

// Review Focus 1: the rows are written before the notice exists. A write that fails alerts
// nobody, and a crash after the write loses the alert instead of sending it twice.
func TestLedgerWrittenBeforeTheNotice(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)))
	broken := newFakeLedger()
	broken.failRecord = errors.New("postgres is down")
	out, err := tickWatch(g, &fakeCRM{}, broken, now).Tick(context.Background(), tickOwner)
	if !errors.Is(err, broken.failRecord) || out.Notice != "" {
		t.Fatalf("a failed write alerted: notice %q, err %v", out.Notice, err)
	}

	ledger := newFakeLedger()
	if crashed, err := tickWatch(g, &fakeCRM{}, ledger, now).Tick(context.Background(), tickOwner); err != nil || crashed.Notice == "" {
		t.Fatalf("first tick: %q, %v", crashed.Notice, err)
	}
	restarted, err := tickWatch(g, &fakeCRM{}, ledger, now.Add(5*time.Minute)).Tick(context.Background(), tickOwner)
	if err != nil || restarted.Notice != "" {
		t.Fatalf("the restarted tick alerted again: %q, %v", restarted.Notice, err)
	}
}

// A lookup that fails leaves the mail for the next tick: it is written unjudged, never quiet, and
// never alerted on a guess. A ledger that cannot be read fails the tick before any lookup.
func TestTickLeavesAMailItCouldNotJudgeForTheNextTick(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)))
	ledger := newFakeLedger()
	out, err := tickWatch(g, &fakeCRM{err: errors.New("crm down")}, ledger, now).Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != "" || ledger.verdicts()["1"] != VerdictUnjudged || !strings.Contains(out.Summary, "unjudged=1") {
		t.Fatalf("notice %q, rows %v, summary %q, err %v", out.Notice, ledger.rows, out.Summary, err)
	}
	g.failRead = true
	if out, err := tickWatch(g, &fakeCRM{}, ledger, now).Tick(context.Background(), tickOwner); err != nil || out.Notice != "" || ledger.verdicts()["1"] != VerdictUnjudged {
		t.Fatalf("an unread text: notice %q, rows %v, err %v", out.Notice, ledger.rows, err)
	}
	g.failRead = false
	if out, err := tickWatch(g, &fakeCRM{}, ledger, now).Tick(context.Background(), tickOwner); err != nil || out.Notice == "" || ledger.verdicts()["1"] != VerdictAlerted {
		t.Fatalf("the next tick did not ask again: notice %q, rows %v, err %v", out.Notice, ledger.rows, err)
	}
	delete(ledger.rows, Key{Account: "a1", MessageID: "1"})
	ledger.failSeen = errors.New("ledger down")
	if _, err := tickWatch(g, &fakeCRM{}, ledger, now).Tick(context.Background(), tickOwner); !errors.Is(err, ledger.failSeen) {
		t.Fatalf("err %v", err)
	}
}

func TestTickOnAnEmptyInboxIsQuiet(t *testing.T) {
	now := fixedNow()
	ledger := newFakeLedger()
	out, err := tickWatch(tickWorld(now), &fakeCRM{}, ledger, now).Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != "" || out.Summary != "inbox=0 new=0 alerted=0 quiet=0 skipped_list=0 unjudged=0 asked=0 capped=0 dropped=0 failing=none" {
		t.Fatalf("outcome %+v, err %v", out, err)
	}
	if _, err := tickWatch(tickWorld(now), &fakeCRM{}, ledger, now).Tick(context.Background(), ""); err == nil {
		t.Fatal("a tick with no identity ran")
	}
}

// An account that cannot be read is counted by kind, never by address, and the others still alert.
func TestTickNamesAFailingAccountByKind(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)))
	g.failList = map[string]bool{"a2": true}
	out, err := tickWatch(g, &fakeCRM{}, newFakeLedger(), now).Tick(context.Background(), tickOwner)
	if err != nil || out.Notice == "" || !strings.HasSuffix(out.Summary, "failing=outlook x1") {
		t.Fatalf("outcome %+v, err %v", out, err)
	}
}
