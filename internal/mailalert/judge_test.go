package mailalert

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/decide"
)

// tickDecider answers the judged mail whose subject is "Offerta <id>" with p[id], 0.1 for any
// other. err fails every call; answer, when set, is the whole answer; stopAt cancels the run on that
// call, counted from 1, and answers with the context's error.
type tickDecider struct {
	p            map[string]float64
	err          error
	answer       *decide.Answer
	stopAt       int
	stop         context.CancelFunc
	states       []string
	instructions []string
}

func (d *tickDecider) decide(ctx context.Context, state string, q decide.Question) (decide.Answer, error) {
	d.states, d.instructions = append(d.states, state), append(d.instructions, q.Instructions)
	if d.stopAt == len(d.states) {
		d.stop()
		return decide.Answer{}, ctx.Err()
	}
	if d.err != nil {
		return decide.Answer{}, d.err
	}
	if d.answer != nil {
		return *d.answer, nil
	}
	p := 0.1
	judged := state[strings.Index(state, judgedHeader):]
	for id, v := range d.p {
		if strings.Contains(judged, "Subject: Offerta "+id+"\n") {
			p = v
		}
	}
	return decide.Answer{Choice: optionSkip, Probabilities: map[string]float64{optionAlert: p, optionSkip: 1 - p}}, nil
}

type fakeSettings struct {
	s      Settings
	err    error
	reads  int
	set    []float64
	setErr error
}

func (f *fakeSettings) Get(_ context.Context, identityID string) (Settings, error) {
	f.reads++
	if identityID != tickOwner {
		return Settings{}, errors.New("another identity's settings")
	}
	return f.s, f.err
}

func (f *fakeSettings) SetThreshold(_ context.Context, identityID string, threshold float64) error {
	if identityID != tickOwner {
		return errors.New("another identity's settings")
	}
	if f.setErr != nil {
		return f.setErr
	}
	f.set = append(f.set, threshold)
	f.s.Threshold = threshold
	return nil
}

// chosen is the person's settings with the day's tag pass already run.
func chosen(sentence string) Settings {
	return Settings{Sentence: sentence, Threshold: DefaultThreshold, TagsReadAt: fixedNow()}
}

func modelWatch(g *fakeGofer, ledger *fakeLedger, now time.Time, d *tickDecider, s Settings) *Watch {
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	w.Decide, w.Settings = d.decide, &fakeSettings{s: s}
	return w
}

func tick(t *testing.T, w *Watch) Outcome {
	t.Helper()
	out, err := w.Tick(context.Background(), tickOwner)
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	return out
}

// tickDown is a tick whose every decision call fails: it is transient (failure.go), and its rows
// are written all the same.
func tickDown(t *testing.T, w *Watch) Outcome {
	t.Helper()
	out, err := w.Tick(context.Background(), tickOwner)
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("Tick: %v, want ErrUnreachable", err)
	}
	return out
}

// seedPool writes eight read mails older than the judged one: two from its sender, two from its
// organisation, four from strangers, the even ones tagged.
func seedPool(ledger *fakeLedger, now time.Time) {
	for i := range 8 {
		address := fmt.Sprintf("z%d@other.it", i)
		switch {
		case i < 2:
			address = "bob@x.it"
		case i < 4:
			address = fmt.Sprintf("anna%d@x.it", i)
		}
		k := Key{Account: "a1", MessageID: fmt.Sprintf("p%d", i)}
		ledger.rows[k] = Row{
			Key: k, Received: now.Add(-time.Duration(i+2) * time.Hour), Verdict: VerdictQuiet,
			Text: Text{From: fmt.Sprintf("P%d <%s>", i, address), Subject: fmt.Sprintf("Esempio %d", i), Lead: "una riga"},
		}
		ledger.tagged[k] = i%2 == 0
	}
}

func TestJudgeAsksWithExamplesAndSentence(t *testing.T) {
	now := fixedNow()
	ledger := newFakeLedger()
	seedPool(ledger, now)
	pool, err := ledger.Pool(context.Background(), tickOwner, time.Time{})
	if err != nil || len(pool) != 8 {
		t.Fatalf("pool %d, %v", len(pool), err)
	}
	received := now.Add(-time.Minute)
	picked := Examples(pool, Mail{Account: "a1", ID: "1", From: "bob@x.it", Received: received}, exampleCount)
	ex := make([]Example, len(picked))
	for i, it := range picked {
		ex[i] = Example{Text: it.Text, Yes: it.Yes}
	}
	sentence := "mail di Monica, clienti con problemi urgenti"
	judged := Text{From: "Bob Rossi <bob@x.it>", Subject: "Offerta 1", Lead: "Ciao, ti scrivo per l'offerta."}
	wantQ, wantState := Ask(Context{WroteBefore: true}, judged, ex, sentence)

	d := &tickDecider{}
	tick(t, modelWatch(tickWorld(now, row("1", "a1", "bob@x.it", received)), ledger, now, d, chosen(sentence)))
	if len(d.states) != 1 || len(picked) != 6 {
		t.Fatalf("calls %d, examples %d", len(d.states), len(picked))
	}
	if d.states[0] != wantState || d.instructions[0] != wantQ.Instructions {
		t.Fatalf("state\n%s\nwant\n%s\ninstructions %q", d.states[0], wantState, d.instructions[0])
	}
	if !strings.Contains(d.states[0], "Example 6,") || strings.Contains(d.states[0], "Example 7,") ||
		strings.Contains(d.states[0], sentence) || strings.Contains(d.instructions[0], "Offerta") {
		t.Fatalf("the sentence goes in the instructions, the mail and six examples in the state: %q", d.states[0])
	}
}

func TestJudgeAlertsAtTheIdentityThreshold(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)), row("2", "a1", "ivo@y.it", now.Add(-2*time.Minute)))
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	w.Decide = (&tickDecider{p: map[string]float64{"1": 0.49, "2": 0.5}}).decide
	out := tick(t, w)
	quiet, alerted := ledger.rows[Key{Account: "a1", MessageID: "1"}], ledger.rows[Key{Account: "a1", MessageID: "2"}]
	if quiet.Verdict != VerdictQuiet || alerted.Verdict != VerdictAlerted {
		t.Fatalf("verdicts = %v", ledger.verdicts())
	}
	for _, r := range []Row{quiet, alerted} {
		if r.Probability == nil || r.Threshold == nil || *r.Threshold != DefaultThreshold {
			t.Fatalf("a model verdict keeps its probability and the threshold it met: %+v", r)
		}
	}
	if *quiet.Probability != 0.49 || *alerted.Probability != 0.5 {
		t.Fatalf("probabilities %v, %v", *quiet.Probability, *alerted.Probability)
	}
	if !strings.Contains(out.Notice, "Offerta 2") || strings.Contains(out.Notice, "Offerta 1") ||
		!strings.Contains(out.Summary, "asked=2 ") {
		t.Fatalf("outcome %+v", out)
	}
}

// A model that fails, or answers no usable probability, leaves the mail for the next tick: never
// quiet on a guess, and never a lost row. The call was still made, so it is asked and counted (I1).
func TestJudgeFailureLeavesMailUnjudged(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)))
	key := Key{Account: "a1", MessageID: "1"}
	for name, d := range map[string]*tickDecider{
		"error":        {err: errors.New("route down")},
		"no alert":     {answer: &decide.Answer{Probabilities: map[string]float64{optionSkip: 1}}},
		"NaN":          {answer: &decide.Answer{Probabilities: map[string]float64{optionAlert: math.NaN()}}},
		"out of range": {answer: &decide.Answer{Probabilities: map[string]float64{optionAlert: 1.5}}},
	} {
		ledger := newFakeLedger()
		out := tickDown(t, modelWatch(g, ledger, now, d, chosen("")))
		r := ledger.rows[key]
		if out.Notice != "" || r.Verdict != VerdictUnjudged || r.Probability != nil || r.Text.Subject != "Offerta 1" ||
			!strings.Contains(out.Summary, "unjudged=1 asked=1 ") || ledger.calls != 1 {
			t.Fatalf("%s: notice %q, row %+v, summary %q", name, out.Notice, r, out.Summary)
		}
		next := &tickDecider{p: map[string]float64{"1": 0.9}}
		if out := tick(t, modelWatch(g, ledger, now.Add(5*time.Minute), next, chosen(""))); len(next.states) != 1 ||
			ledger.rows[key].Verdict != VerdictAlerted || out.Notice == "" {
			t.Fatalf("%s: the next tick did not ask again: %v, %q", name, ledger.verdicts(), out.Notice)
		}
	}
}

// With the model on, a settings or pool that cannot be read fails the tick before any row is
// written: a mail asked without the person's criterion or examples would be judged on a guess.
func TestJudgeReadErrorsFailTheTickBeforeAnyRow(t *testing.T) {
	now := fixedNow()
	broken := errors.New("postgres down")
	for name, breakIt := range map[string]func(*fakeLedger, *fakeSettings){
		"settings": func(_ *fakeLedger, s *fakeSettings) { s.err = broken },
		"pool":     func(l *fakeLedger, _ *fakeSettings) { l.failPool = broken },
	} {
		ledger := newFakeLedger()
		settings := &fakeSettings{s: chosen("")}
		breakIt(ledger, settings)
		d := &tickDecider{p: map[string]float64{"1": 0.9}}
		w := tickWatch(tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute))), &fakeCRM{}, ledger, now)
		w.Decide, w.Settings = d.decide, settings
		out, err := w.Tick(context.Background(), tickOwner)
		if !errors.Is(err, broken) || out.Notice != "" || ledger.records != 0 || len(d.states) != 0 {
			t.Fatalf("%s: notice %q, records %d, calls %d, err %v", name, out.Notice, ledger.records, len(d.states), err)
		}
	}
}

// A mail that could not be judged inside the two days is dropped with a ledger line; a younger one
// waits. With the route off too: the drop is the ledger's, not the model's.
func TestUnjudgedPastTwoDaysIsDropped(t *testing.T) {
	now := fixedNow()
	for _, d := range []Decider{nil, (&tickDecider{}).decide} {
		ledger := newFakeLedger()
		old, young := Key{Account: "a1", MessageID: "old"}, Key{Account: "a1", MessageID: "young"}
		ledger.rows[old] = Row{Key: old, Received: now.Add(-inboxLookback - time.Second), Verdict: VerdictUnjudged}
		ledger.rows[young] = Row{Key: young, Received: now.Add(-inboxLookback + time.Hour), Verdict: VerdictUnjudged}
		w := tickWatch(tickWorld(now), &fakeCRM{}, ledger, now)
		w.Decide, w.Settings = d, &fakeSettings{s: chosen("")}
		out := tick(t, w)
		if got := ledger.verdicts(); got["old"] != VerdictDropped || got["young"] != VerdictUnjudged || !strings.Contains(out.Summary, "dropped=1 ") {
			t.Fatalf("verdicts %v, summary %q", got, out.Summary)
		}
		if seen, _ := ledger.Seen(context.Background(), tickOwner, []Key{old}); !seen[old] {
			t.Fatal("a dropped mail is settled")
		}
	}
}

// The day's calls are counted from midnight in the person's zone: past 200 the baseline decides
// and the row says so, and the next local day starts again from none.
func TestCapHandsOverToBaseline(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	midnight := time.Date(2026, 12, 15, 23, 0, 0, 0, time.UTC) // 16 December begins in Rome
	for name, c := range map[string]struct {
		now, day      time.Time
		asked, capped int
	}{
		"just before midnight in Rome": {time.Date(2026, 12, 16, 22, 59, 0, 0, time.UTC), midnight, 2, 1},
		"just after midnight in Rome":  {time.Date(2026, 12, 16, 23, 30, 0, 0, time.UTC), midnight.Add(24 * time.Hour), 3, 0},
	} {
		now := c.now
		g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)), row("2", "a1", "bob@x.it", now.Add(-2*time.Minute)),
			row("3", "a1", "bob@x.it", now.Add(-3*time.Minute)))
		ledger := newFakeLedger()
		ledger.callsDay, ledger.calls = midnight, dailyModelCalls-2
		d := &tickDecider{}
		w := modelWatch(g, ledger, now, d, chosen(""))
		w.Zone = func(context.Context, string) *time.Location { return rome }
		out := tick(t, w)
		if len(d.states) != c.asked || len(ledger.takes) == 0 || !ledger.takes[0].Equal(c.day) || !ledger.callsDay.Equal(c.day) {
			t.Fatalf("%s: calls %d, taken on %v, counted since %v, want %v", name, len(d.states), ledger.takes, ledger.callsDay, c.day)
		}
		if !strings.Contains(out.Summary, fmt.Sprintf("asked=%d capped=%d ", c.asked, c.capped)) {
			t.Fatalf("%s: summary %q", name, out.Summary)
		}
		if c.capped == 0 {
			continue
		}
		capped := ledger.rows[Key{Account: "a1", MessageID: "3"}]
		if ledger.verdicts()["1"] != VerdictQuiet || ledger.verdicts()["2"] != VerdictQuiet ||
			capped.Verdict != VerdictBaselineCapAlerted || capped.Probability != nil || capped.Reason != "le hai già scritto" {
			t.Fatalf("%s: verdicts %v, capped %+v", name, ledger.verdicts(), capped)
		}
		if !strings.Contains(out.Notice, "Offerta 3") || strings.Contains(out.Notice, "Offerta 1") {
			t.Fatalf("%s: the baseline's alert goes out: %+v", name, out)
		}
	}
}

// I1: every call started counts, answered or not. A route that always fails is called until the
// day's 200 are spent; then the baseline decides, and no later tick that day calls it again.
func TestARouteThatAlwaysFailsStopsAtTheCap(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)), row("2", "a1", "eve@y.it", now.Add(-2*time.Minute)),
		row("3", "a1", "bob@x.it", now.Add(-3*time.Minute)))
	ledger := newFakeLedger()
	d := &tickDecider{err: errors.New("502 from the route")}
	for range 250 {
		// Down until the cap is reached, the tick that reaches it included or not.
		if _, err := modelWatch(g, ledger, now, d, chosen("")).Tick(context.Background(), tickOwner); err != nil && !errors.Is(err, ErrUnreachable) {
			t.Fatalf("Tick: %v", err)
		}
	}
	if len(d.states) != dailyModelCalls || ledger.calls != dailyModelCalls {
		t.Fatalf("calls %d, counted %d, want %d", len(d.states), ledger.calls, dailyModelCalls)
	}
	for id, v := range ledger.verdicts() {
		if want := map[bool]Verdict{true: VerdictBaselineCapAlerted, false: VerdictBaselineCap}[id != "2"]; v != want {
			t.Fatalf("mail %s is %s past the cap, want %s: %v", id, v, want, ledger.verdicts())
		}
	}
}

// A call the day's counter cannot take is not made: the mail waits unjudged, never asked uncounted.
func TestACallTheCounterCannotTakeIsNotMade(t *testing.T) {
	now := fixedNow()
	ledger := newFakeLedger()
	ledger.failTake = errors.New("postgres down")
	d := &tickDecider{p: map[string]float64{"1": 0.9}}
	out := tick(t, modelWatch(tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute))), ledger, now, d, chosen("")))
	if len(d.states) != 0 || ledger.verdicts()["1"] != VerdictUnjudged || out.Notice != "" ||
		!strings.Contains(out.Summary, "unjudged=1 asked=0 ") {
		t.Fatalf("calls %d, verdicts %v, outcome %+v", len(d.states), ledger.verdicts(), out)
	}
}

// m6: the margin holds at every call start. Reads and arms that eat into it leave the mail
// unjudged with its text, and no call is made or counted.
func TestNoCallStartsInsideTheMargin(t *testing.T) {
	now := fixedNow()
	ledger := newFakeLedger()
	d := &tickDecider{p: map[string]float64{"1": 0.9}}
	settings := chosen("")
	settings.Memory = true
	w := modelWatch(tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute))), ledger, now, d, settings)
	w.Memory = func(context.Context, string, time.Time) (string, error) {
		time.Sleep(time.Second)
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), settleGrace+askMargin+500*time.Millisecond)
	defer cancel()
	out, err := w.Tick(ctx, tickOwner)
	r := ledger.rows[Key{Account: "a1", MessageID: "1"}]
	if err != nil || len(d.states) != 0 || len(ledger.takes) != 0 || out.Notice != "" ||
		r.Verdict != VerdictUnjudged || r.Text.Subject != "Offerta 1" {
		t.Fatalf("calls %d, takes %d, row %+v, notice %q, err %v", len(d.states), len(ledger.takes), r, out.Notice, err)
	}
}

func TestReasonFallsBackWhenNoFactHolds(t *testing.T) {
	now := fixedNow()
	for sentence, want := range map[string]string{
		"clienti con problemi urgenti": "secondo il tuo criterio",
		"":                             "simile alle mail che hai segnato",
	} {
		g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)), row("2", "a1", "bob@x.it", now.Add(-2*time.Minute)))
		ledger := newFakeLedger()
		tick(t, modelWatch(g, ledger, now, &tickDecider{p: map[string]float64{"1": 0.9, "2": 0.9}}, chosen(sentence)))
		if got := ledger.rows[Key{Account: "a1", MessageID: "1"}].Reason; got != want {
			t.Fatalf("sentence %q: reason %q, want %q", sentence, got, want)
		}
		if got := ledger.rows[Key{Account: "a1", MessageID: "2"}].Reason; got != "le hai già scritto" {
			t.Fatalf("a fact that held is the reason: %q", got)
		}
	}
}

// With the route off the model's state is never read: no settings, no pool, no counter.
func TestRouteOffUsesBaseline(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)), row("2", "a1", "eve@y.it", now.Add(-3*time.Minute)))
	ledger := newFakeLedger()
	ledger.failPool, ledger.failTake = errors.New("pool down"), errors.New("counter down")
	settings := &fakeSettings{err: errors.New("settings down")}
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	w.Settings = settings
	out := tick(t, w)
	if out.Notice != "📬 Gmail · Bob Rossi <bob@x.it> — Offerta 1\nle hai già scritto" ||
		ledger.verdicts()["1"] != VerdictAlerted || ledger.verdicts()["2"] != VerdictQuiet {
		t.Fatalf("notice %q, verdicts %v", out.Notice, ledger.verdicts())
	}
	if settings.reads != 0 || len(ledger.takes) != 0 || g.allReads != 0 {
		t.Fatalf("the route is off, yet settings %d, counter %d, tag reads %d", settings.reads, len(ledger.takes), g.allReads)
	}
}

// Review Focus 4: a tick near its deadline starts no call, and its mail waits for the next tick.
func TestTickStopsAskingBeforeBudget(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)), row("2", "a1", "eve@y.it", now.Add(-2*time.Minute)))
	ledger := newFakeLedger()
	d := &tickDecider{p: map[string]float64{"1": 0.9}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := modelWatch(g, ledger, now, d, chosen("")).Tick(ctx, tickOwner)
	if err != nil || out.Notice != "" || len(d.states) != 0 || g.calls["read_message"] != 0 {
		t.Fatalf("notice %q, calls %d, reads %d, err %v", out.Notice, len(d.states), g.calls["read_message"], err)
	}
	if got := ledger.verdicts(); got["1"] != VerdictUnjudged || got["2"] != VerdictUnjudged || !strings.Contains(out.Summary, "unjudged=2 ") {
		t.Fatalf("verdicts %v, summary %q", got, out.Summary)
	}
}

// m1: a run that ends mid-tick keeps the verdicts already reached, and tells their alert.
func TestTickStopsAtTheDeadlineKeepingWhatItDecided(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)), row("2", "a1", "eve@y.it", now.Add(-2*time.Minute)),
		row("3", "a1", "ivo@y.it", now.Add(-3*time.Minute)))
	ledger := newFakeLedger()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := &tickDecider{p: map[string]float64{"1": 0.9}, stopAt: 2, stop: cancel}
	out, err := modelWatch(g, ledger, now, d, chosen("")).Tick(ctx, tickOwner)
	if err != nil || !strings.Contains(out.Notice, "Offerta 1") || len(d.states) != 2 {
		t.Fatalf("notice %q, calls %d, err %v", out.Notice, len(d.states), err)
	}
	if got := ledger.verdicts(); got["1"] != VerdictAlerted || got["2"] != VerdictUnjudged || got["3"] != VerdictUnjudged {
		t.Fatalf("verdicts %v", got)
	}
}

// armWatch records each arm's queries; memory and documents answer what the maps hold, else a
// text far past the cap.
type armRecorder struct {
	queries []string
	asOf    []time.Time
	answer  string
	fail    map[string]error
}

func (a *armRecorder) lookup(_ context.Context, query string, asOf time.Time) (string, error) {
	a.queries, a.asOf = append(a.queries, query), append(a.asOf, asOf)
	if err := a.fail[query]; err != nil {
		return "", err
	}
	return a.answer, nil
}

func armsWatch(g *fakeGofer, ledger *fakeLedger, now time.Time, d *tickDecider, s Settings, memory, documents *armRecorder) *Watch {
	w := modelWatch(g, ledger, now, d, s)
	w.Memory, w.Documents = memory.lookup, documents.lookup
	return w
}

func TestArmsOffSendNothing(t *testing.T) {
	now := fixedNow()
	memory, documents := &armRecorder{answer: "fatto"}, &armRecorder{answer: "passo"}
	d := &tickDecider{}
	tick(t, armsWatch(tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute))), newFakeLedger(), now, d, chosen(""), memory, documents))
	if len(memory.queries) != 0 || len(documents.queries) != 0 || len(d.states) != 1 || strings.Contains(d.states[0], armLabel) {
		t.Fatalf("arms off: lookups %v %v, state %q", memory.queries, documents.queries, d.states)
	}
}

func TestArmsOnShareOneCall(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)), row("2", "a1", "eve@y.it", now.Add(-2*time.Minute)))
	memory := &armRecorder{answer: strings.Repeat("m", 700) + forged}
	documents := &armRecorder{answer: strings.Repeat("d", 700)}
	s := chosen("")
	s.Memory, s.Documents = true, true
	d := &tickDecider{}
	tick(t, armsWatch(g, newFakeLedger(), now, d, s, memory, documents))
	if len(d.states) != 2 {
		t.Fatalf("one call per mail, not %d", len(d.states))
	}
	if strings.Join(memory.queries, ",") != "bob@x.it,eve@y.it" || strings.Join(documents.queries, ",") != "Offerta 1,Offerta 2" {
		t.Fatalf("queries %v, %v", memory.queries, documents.queries)
	}
	if !memory.asOf[0].Equal(now.Add(-time.Minute)) || !documents.asOf[1].Equal(now.Add(-2*time.Minute)) {
		t.Fatalf("a lookup is as of the mail's arrival: %v, %v", memory.asOf, documents.asOf)
	}
	for _, state := range d.states {
		if strings.Count(state, armLabel) != 1 || linesStarting(state, judgedHeader) != 1 || linesStarting(state, "Example") != 0 ||
			!strings.Contains(state, strings.Repeat("m", armRunes)) || strings.Contains(state, strings.Repeat("m", armRunes+1)) ||
			!strings.Contains(state, strings.Repeat("d", armRunes)) || strings.Contains(state, strings.Repeat("d", armRunes+1)) {
			t.Fatalf("each arm is capped at %d runes on the judged mail's one line: %q", armRunes, state)
		}
	}
}

// An arm that fails leaves the mail unjudged; an arm the person has no mount for gives no text,
// as a CRM they do not have gives no facts (Ruling 4).
func TestArmsThatFailLeaveTheMailUnjudged(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)), row("2", "a1", "eve@y.it", now.Add(-2*time.Minute)))
	memory := &armRecorder{answer: "fatto", fail: map[string]error{
		"bob@x.it": fmt.Errorf("memory_recall: %w", ErrNotConfigured), "eve@y.it": errors.New("memory down"),
	}}
	documents := &armRecorder{answer: "passo"}
	s := chosen("")
	s.Memory, s.Documents = true, true
	ledger := newFakeLedger()
	d := &tickDecider{p: map[string]float64{"1": 0.9, "2": 0.9}}
	out := tick(t, armsWatch(g, ledger, now, d, s, memory, documents))
	if got := ledger.verdicts(); got["1"] != VerdictAlerted || got["2"] != VerdictUnjudged || len(d.states) != 1 {
		t.Fatalf("verdicts %v, calls %d", got, len(d.states))
	}
	if strings.Contains(d.states[0], "fatto") || !strings.Contains(d.states[0], armLabel+"passo\n") || strings.Contains(out.Notice, "Offerta 2") {
		t.Fatalf("state %q, notice %q", d.states[0], out.Notice)
	}
}
