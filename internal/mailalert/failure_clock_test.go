package mailalert

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	openai "github.com/openai/openai-go/v3"

	"github.com/chetto1983/aura/internal/decide"
)

const contextAlarm = "Non riesco a valutare la posta (contesto non disponibile) dalle 12:00"

func statusError(code int) error {
	return fmt.Errorf("choose: %w", &openai.Error{StatusCode: code})
}

// failingFirst fails the first n calls with err and answers the others as tickDecider does.
func failingFirst(err error, n int) (Decider, *int) {
	calls := 0
	answers := &tickDecider{}
	return func(ctx context.Context, state string, q decide.Question) (decide.Answer, error) {
		if calls++; calls <= n {
			return decide.Answer{}, err
		}
		return answers.decide(ctx, state, q)
	}, &calls
}

// addMail puts a mail from from in a1's inbox at at, with a text read_message answers.
func addMail(g *fakeGofer, id, from string, at time.Time) {
	g.inbox["a1"] = append([]map[string]any{row(id, "a1", from, at)}, g.inbox["a1"]...)
	g.read[id] = map[string]any{"id": id, "from": map[string]any{"name": "Eve", "email": from}, "subject": "Offerta " + id, "body": "ciao"}
}

// Ruling 13: a question the route refuses (400, 413, 422) or answers with nothing to act on gets the
// same answer again, so its mail is settled by the baseline at once, under its own verdict, and the
// mails after it are still asked. No later tick asks it again.
func TestARefusedMailIsSettledByTheBaselineAtOnce(t *testing.T) {
	for name, refusal := range map[string]error{
		"400": statusError(400), "413": statusError(413), "422": statusError(422),
		"malformed": fmt.Errorf("%w: no probabilities", decide.ErrMalformed),
	} {
		now := fixedNow()
		g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)), row("2", "a1", "eve@y.it", now.Add(-2*time.Minute)),
			row("3", "a1", "eve@y.it", now.Add(-3*time.Minute)))
		ledger := newFakeLedger()
		w := tickWatch(g, &fakeCRM{}, ledger, now)
		d, calls := failingFirst(refusal, 1)
		w.Decide = d
		out, err := w.Tick(context.Background(), tickOwner)
		if err != nil || *calls != 3 || ledger.calls != 3 || !strings.Contains(out.Summary, "rejected=1") || !strings.Contains(out.Notice, "Offerta 1") {
			t.Fatalf("%s: calls %d, counted %d, outcome %+v, err %v", name, *calls, ledger.calls, out, err)
		}
		refused := ledger.rows[Key{Account: "a1", MessageID: "1"}]
		if refused.Verdict != VerdictBaselineRejectedAlerted || refused.Probability != nil || refused.Reason != "le hai già scritto" {
			t.Fatalf("%s: refused row %+v", name, refused)
		}
		if v := ledger.verdicts(); v["2"] != VerdictQuiet || v["3"] != VerdictQuiet {
			t.Fatalf("%s: verdicts %v", name, v)
		}
		if _, err := tickAt(w, now.Add(5*time.Minute)); err != nil || *calls != 3 {
			t.Fatalf("%s: the refused mail was asked again: calls %d, err %v", name, *calls, err)
		}
	}
}

// An answer with no usable probability for alert is the same refusal, read by the tick rather than
// by decide. The call was made, so it is asked and counted (I1).
func TestAnAnswerWithNoAlertProbabilityIsSettledByTheBaseline(t *testing.T) {
	now := fixedNow()
	for name, answer := range map[string]map[string]float64{
		"no alert":     {optionSkip: 1},
		"NaN":          {optionAlert: math.NaN()},
		"out of range": {optionAlert: 1.5},
	} {
		g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)))
		ledger := newFakeLedger()
		d := &tickDecider{answer: &decide.Answer{Probabilities: answer}}
		out := tickDown(t, modelWatch(g, ledger, now, d, chosen("")))
		r := ledger.rows[Key{Account: "a1", MessageID: "1"}]
		if r.Verdict != VerdictBaselineRejected || r.Probability != nil || out.Notice != "" || ledger.calls != 1 ||
			!strings.Contains(out.Summary, "asked=1 ") || !strings.Contains(out.Summary, "model=malformed") {
			t.Fatalf("%s: row %+v, outcome %+v", name, r, out)
		}
	}
}

// Everything that is not a refusal of the one question is the route's, an unknown status included:
// the tick asks no more after it, and its mail waits unjudged for the next tick.
func TestARouteWideFailureStopsAskingForTheTick(t *testing.T) {
	for name, failure := range map[string]error{
		"401": statusError(401), "402": statusError(402), "403": statusError(403), "404": statusError(404),
		"408": statusError(408), "418": statusError(418), "429": statusError(429), "500": statusError(500),
		"502": statusError(502), "no credential": decide.ErrNoCredential, "transport": errors.New("dial tcp: refused"),
		"timeout": context.DeadlineExceeded,
	} {
		now := fixedNow()
		g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)), row("2", "a1", "eve@y.it", now.Add(-2*time.Minute)),
			row("3", "a1", "eve@y.it", now.Add(-3*time.Minute)))
		ledger := newFakeLedger()
		w := tickWatch(g, &fakeCRM{}, ledger, now)
		d, calls := failingFirst(failure, 1000)
		w.Decide = d
		out, err := w.Tick(context.Background(), tickOwner)
		if !errors.Is(err, ErrUnreachable) || *calls != 1 || ledger.calls != 1 || !strings.Contains(out.Summary, "unjudged=3 asked=1 ") {
			t.Fatalf("%s: calls %d, counted %d, summary %q, err %v", name, *calls, ledger.calls, out.Summary, err)
		}
		if !ledger.failing.Equal(now) || ledger.cause != causeModel {
			t.Fatalf("%s: clock %v %q", name, ledger.failing, ledger.cause)
		}
	}
}

// I2: a route that refuses every mail, or answers every one malformed, settles each by the baseline
// at once, so the day's calls are not spent on asking again; its failing ticks still count for the
// hour, the quiet ticks between them leave the clock, and the first failing tick past the hour alarms.
func TestARouteThatRefusesEveryMailStillAlarms(t *testing.T) {
	for name, refusal := range map[string]error{"400": statusError(400), "malformed": fmt.Errorf("%w: x", decide.ErrMalformed)} {
		now := fixedNow()
		g := tickWorld(now)
		for i := range 20 {
			addMail(g, fmt.Sprintf("m%d", i), "eve@y.it", now.Add(-time.Duration(i+1)*time.Minute))
		}
		ledger := newFakeLedger()
		w := tickWatch(g, &fakeCRM{}, ledger, now)
		d, calls := failingFirst(refusal, 1000)
		w.Decide = d
		out, err := tickAt(w, now)
		if !errors.Is(err, ErrUnreachable) || *calls != 20 || !strings.Contains(out.Summary, "capped=0 dropped=0 rejected=20 ") {
			t.Fatalf("%s: calls %d, summary %q, err %v", name, *calls, out.Summary, err)
		}
		for id, v := range ledger.verdicts() {
			if v != VerdictBaselineRejected {
				t.Fatalf("%s: mail %s is %s", name, id, v)
			}
		}
		for _, quiet := range []time.Duration{5 * time.Minute, 30 * time.Minute} {
			if out, err := tickAt(w, now.Add(quiet)); err != nil || out.Notice != "" || !ledger.failing.Equal(now) {
				t.Fatalf("%s: at %v: %q, %v, clock %v", name, quiet, out.Notice, err, ledger.failing)
			}
		}
		addMail(g, "late", "eve@y.it", now.Add(59*time.Minute))
		if out, err := tickAt(w, now.Add(59*time.Minute)); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
			t.Fatalf("%s: 59 min: %q, %v", name, out.Notice, err)
		}
		addMail(g, "later", "eve@y.it", now.Add(time.Hour))
		if out, err := tickAt(w, now.Add(time.Hour)); err != nil || out.Notice != modelAlarm {
			t.Fatalf("%s: 1 h: %q, %v", name, out.Notice, err)
		}
	}
}

// A tick that reaches the cap with no answer shows nothing of the model: it leaves the clock, and the
// alarm, claimed later by a tick that fails for another cause, names the cause the stretch began
// with (m8).
func TestACappedTickLeavesTheClockAndTheAlarmNamesTheFirstCause(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)))
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	d, _ := failingFirst(statusError(502), 1000)
	w.Decide = d
	if _, err := tickAt(w, now); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("first: %v", err)
	}
	ledger.calls = dailyModelCalls
	out, err := tickAt(w, now.Add(30*time.Minute))
	if err != nil || ledger.verdicts()["1"] != VerdictBaselineCap || !ledger.failing.Equal(now) {
		t.Fatalf("capped: %+v, %v, verdicts %v, clock %v", out, err, ledger.verdicts(), ledger.failing)
	}
	g.failAccounts = true
	if out, err := tickAt(w, now.Add(time.Hour)); err != nil || out.Notice != modelAlarm {
		t.Fatalf("1 h: %q, %v", out.Notice, err)
	}
}

// Only an answer, or the route switched off, shows the model working again.
func TestAnAnswerOrTheRouteOffClearsTheModelClock(t *testing.T) {
	for name, recover := range map[string]func(w *Watch){
		"an answer": func(w *Watch) { w.Decide = (&tickDecider{}).decide },
		"route off": func(w *Watch) { w.Decide = nil },
	} {
		now := fixedNow()
		g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)))
		ledger := newFakeLedger()
		w := tickWatch(g, &fakeCRM{}, ledger, now)
		d, _ := failingFirst(statusError(502), 1000)
		w.Decide = d
		_, _ = tickAt(w, now)
		recover(w)
		if _, err := tickAt(w, now.Add(10*time.Minute)); err != nil || !ledger.failing.IsZero() {
			t.Fatalf("%s: err %v, clock %v", name, err, ledger.failing)
		}
	}
}

// A stretch Gofer began ends when the mail reads again, though there is nothing to ask: a lone 502
// two hours later starts its own hour instead of alarming at once about the old outage.
func TestAMailStretchEndsWhenTheMailReadsAgain(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.failAccounts = true
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	d, _ := failingFirst(statusError(502), 1000)
	w.Decide = d
	if _, err := tickAt(w, now); !errors.Is(err, ErrUnreachable) || ledger.cause != causeMail {
		t.Fatalf("down: %v, cause %q", err, ledger.cause)
	}
	g.failAccounts = false
	if _, err := tickAt(w, now.Add(5*time.Minute)); err != nil || !ledger.failing.IsZero() {
		t.Fatalf("back: %v, clock %v", err, ledger.failing)
	}
	addMail(g, "1", "eve@y.it", now.Add(2*time.Hour))
	if out, err := tickAt(w, now.Add(2*time.Hour)); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
		t.Fatalf("a lone 502: %q, %v", out.Notice, err)
	}
}

// I3: a Sent search, read_message or arm that fails for every fresh mail leaves it unjudged with no
// model call to fail, and is still a failing tick: after the hour one alarm says the mail cannot be
// weighed.
func TestAContextThatAlwaysFailsAlarmsAfterTheHour(t *testing.T) {
	for name, breakIt := range map[string]func(g *fakeGofer, w *Watch){
		"the Sent search, route off": func(g *fakeGofer, w *Watch) { g.failSearch = true },
		"read_message":               func(g *fakeGofer, w *Watch) { g.failRead = true; w.Decide = (&tickDecider{}).decide },
		"the memory arm": func(_ *fakeGofer, w *Watch) {
			s := chosen("")
			s.Memory = true
			w.Decide, w.Settings = (&tickDecider{}).decide, &fakeSettings{s: s}
			w.Memory = func(context.Context, string, time.Time) (string, error) { return "", errors.New("memory down") }
		},
	} {
		now := fixedNow()
		g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)))
		ledger := newFakeLedger()
		w := tickWatch(g, &fakeCRM{}, ledger, now)
		breakIt(g, w)
		for _, at := range []time.Duration{0, 30 * time.Minute} {
			if out, err := tickAt(w, now.Add(at)); !errors.Is(err, ErrUnreachable) || out.Notice != "" || ledger.verdicts()["1"] != VerdictUnjudged {
				t.Fatalf("%s: at %v: %q, %v, %v", name, at, out.Notice, err, ledger.verdicts())
			}
		}
		if out, err := tickAt(w, now.Add(time.Hour)); err != nil || out.Notice != contextAlarm {
			t.Fatalf("%s: 1 h: %q, %v", name, out.Notice, err)
		}
	}
}

// I3: a decision route that cannot be read fails the tick before any mail is read, and counts for
// the model's hour like a call that fails.
func TestARouteThatCannotBeReadAlarmsAfterTheHour(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	broken := errors.New("settings down")
	if out, err := w.RouteUnreadable(context.Background(), tickOwner, broken); !errors.Is(err, ErrUnreachable) || !errors.Is(err, broken) || out.Notice != "" {
		t.Fatalf("first: %+v, %v", out, err)
	}
	w.Now = func() time.Time { return now.Add(time.Hour) }
	if out, err := w.RouteUnreadable(context.Background(), tickOwner, broken); err != nil || out.Notice != modelAlarm {
		t.Fatalf("1 h: %q, %v", out.Notice, err)
	}
	if len(g.calls) != 0 {
		t.Fatalf("mail read: %v", g.calls)
	}
}

// m5: a tick whose failure the ledger cannot note still ends transient, not as a good tick.
func TestAFailureTheLedgerCannotNoteStillEndsTransient(t *testing.T) {
	now := fixedNow()
	_, ledger, w, _ := failingModel(now)
	ledger.failFail = errors.New("postgres down")
	if out, err := tickAt(w, now); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
		t.Fatalf("%+v, %v", out, err)
	}
}

// m7: a mail with no sender has nobody to look up. It is settled by the baseline at once, with no
// context read and no call, instead of being tried every tick until it is dropped.
func TestAMailWithNoSenderIsSettledAtOnce(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "", now.Add(-time.Minute)))
	ledger := newFakeLedger()
	d := &tickDecider{}
	out := tick(t, modelWatch(g, ledger, now, d, chosen("")))
	if ledger.verdicts()["1"] != VerdictQuiet || len(d.states) != 0 || g.calls["search_messages"] != 0 || !ledger.failing.IsZero() || out.Notice != "" {
		t.Fatalf("verdicts %v, calls %d, gofer %v, clock %v", ledger.verdicts(), len(d.states), g.calls, ledger.failing)
	}
}
