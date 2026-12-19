package mailalert

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const (
	reauthLine  = "Riautorizza l'account outlook in Posta: non riesco a leggerlo"
	mailAlarm   = "Non riesco a leggere la posta da un'ora"
	modelAlarm  = "Non riesco a chiedere al modello da un'ora"
	oneAlertFor = "📬 Gmail · Bob Rossi <bob@x.it> — Offerta 1\nle hai già scritto"
)

func tickAt(w *Watch, at time.Time) (Outcome, error) {
	w.Now = func() time.Time { return at }
	return w.Tick(context.Background(), tickOwner)
}

// Review Focus 5: an account that needs re-authorization is named once, by its kind, and the other
// accounts still alert; it does not fail the tick.
func TestReauthAccountNamedOnceOthersStillAlert(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)))
	g.accounts[1]["sync_error"] = "token expired for ada@secret.test"
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	out, err := w.Tick(context.Background(), tickOwner)
	if err != nil {
		t.Fatalf("a re-authorization failed the tick: %v", err)
	}
	if want := oneAlertFor + "\n\n" + reauthLine; out.Notice != want {
		t.Fatalf("notice = %q, want %q", out.Notice, want)
	}
	if strings.Contains(out.Notice+out.Summary, "secret") || ledger.verdicts()["1"] != VerdictAlerted {
		t.Fatalf("address leaked or the other account did not alert: %q %q %v", out.Notice, out.Summary, ledger.verdicts())
	}
	g.inbox["a1"] = append([]map[string]any{row("2", "a1", "bob@x.it", now.Add(-time.Minute))}, g.inbox["a1"]...)
	g.read["2"] = map[string]any{"id": "2", "from": map[string]any{"name": "Bob Rossi", "email": "bob@x.it"}, "subject": "Offerta 2", "body": "ciao"}
	again, err := tickAt(w, now.Add(5*time.Minute))
	if err != nil || strings.Contains(again.Notice, "Riautorizza") || !strings.Contains(again.Notice, "Offerta 2") {
		t.Fatalf("second tick named it again or lost the alert: %q, %v", again.Notice, err)
	}
	if !ledger.failing.IsZero() {
		t.Fatal("a re-authorization started the hour of failures")
	}
}

// Every account needing re-authorization is still not an outage: nothing is read, nothing is
// retried, and the person is told once.
func TestEveryAccountNeedingReauthIsNamedOnceWithoutAnError(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.accounts[0]["sync_error"] = "expired"
	g.accounts[1]["sync_error"] = "expired"
	w := tickWatch(g, &fakeCRM{}, newFakeLedger(), now)
	out, err := w.Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != "Riautorizza l'account Gmail in Posta: non riesco a leggerlo\n"+reauthLine {
		t.Fatalf("notice %q, err %v", out.Notice, err)
	}
	if out, err := tickAt(w, now.Add(5*time.Minute)); err != nil || out.Notice != "" {
		t.Fatalf("second tick: %q, %v", out.Notice, err)
	}
}

func TestAccountBackFromReauthCanBeNamedAgain(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.accounts[1]["sync_error"] = "expired"
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	if out, err := w.Tick(context.Background(), tickOwner); err != nil || out.Notice != reauthLine {
		t.Fatalf("first: %q, %v", out.Notice, err)
	}
	delete(g.accounts[1], "sync_error")
	if out, err := tickAt(w, now.Add(5*time.Minute)); err != nil || out.Notice != "" || len(ledger.named) != 0 {
		t.Fatalf("back: %q, %v, named %v", out.Notice, err, ledger.named)
	}
	g.accounts[1]["sync_error"] = "expired again"
	if out, err := tickAt(w, now.Add(10*time.Minute)); err != nil || out.Notice != reauthLine {
		t.Fatalf("again: %q, %v", out.Notice, err)
	}
}

// Unreachable is a transient tick: it fails without a notice until the hour, then one alarm says so
// (the tick that tells it ends well, since the scheduler tells nothing of a failed run), then
// nothing more however long it lasts.
func TestUnreachableIsTransientThenOneAlarmAfterAnHour(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.failAccounts = true
	w := tickWatch(g, &fakeCRM{}, newFakeLedger(), now)
	for _, step := range []struct {
		after time.Duration
		alarm bool
	}{{0, false}, {5 * time.Minute, false}, {59*time.Minute + 59*time.Second, false}, {time.Hour, true}, {65 * time.Minute, false}, {3 * time.Hour, false}} {
		out, err := tickAt(w, now.Add(step.after))
		if step.alarm {
			if err != nil || out.Notice != mailAlarm {
				t.Fatalf("at %v: notice %q, err %v", step.after, out.Notice, err)
			}
			continue
		}
		if !errors.Is(err, ErrUnreachable) || out.Notice != "" {
			t.Fatalf("at %v: notice %q, err %v", step.after, out.Notice, err)
		}
	}
}

// failing_since lives in the database: a restart in the middle of the outage is a new Watch over
// the same ledger, and its hour is not counted again.
func TestARestartInTheMiddleOfAnOutageKeepsItsHour(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.failAccounts = true
	ledger := newFakeLedger()
	if _, err := tickAt(tickWatch(g, &fakeCRM{}, ledger, now), now); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("err %v", err)
	}
	restarted := tickWatch(g, &fakeCRM{}, ledger, now)
	if out, err := tickAt(restarted, now.Add(61*time.Minute)); err != nil || out.Notice != mailAlarm {
		t.Fatalf("after the restart: %q, %v", out.Notice, err)
	}
}

func TestRecoveryClearsTheAlarm(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.failAccounts = true
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	_, _ = tickAt(w, now)
	if out, _ := tickAt(w, now.Add(time.Hour)); out.Notice != mailAlarm {
		t.Fatalf("no alarm: %q", out.Notice)
	}
	g.failAccounts = false
	if out, err := tickAt(w, now.Add(70*time.Minute)); err != nil || out.Notice != "" || !ledger.failing.IsZero() || ledger.alarmed {
		t.Fatalf("recovery: %q, %v, failing %v, alarmed %v", out.Notice, err, ledger.failing, ledger.alarmed)
	}
	// A failure that clears and returns starts its hour again: 59 minutes in, no alarm.
	g.failAccounts = true
	back := now.Add(80 * time.Minute)
	_, _ = tickAt(w, back)
	if out, err := tickAt(w, back.Add(59*time.Minute)); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
		t.Fatalf("a returning failure kept the old hour: %q, %v", out.Notice, err)
	}
	if out, err := tickAt(w, back.Add(time.Hour)); err != nil || out.Notice != mailAlarm {
		t.Fatalf("a later failure did not alarm again: %q, %v", out.Notice, err)
	}
}

// A ledger that cannot note the failure fails the tick closed: no alarm is told on a guess.
func TestAFailureTheLedgerCannotNoteTellsNothing(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.failAccounts = true
	ledger := newFakeLedger()
	ledger.failFail = errors.New("postgres down")
	out, err := tickAt(tickWatch(g, &fakeCRM{}, ledger, now), now.Add(2*time.Hour))
	if err == nil || errors.Is(err, ErrUnreachable) || out.Notice != "" {
		t.Fatalf("notice %q, err %v", out.Notice, err)
	}
}

func failingModel(now time.Time) (*fakeGofer, *fakeLedger, *Watch, *fakeDecider) {
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)))
	d := &fakeDecider{failAt: 1, err: errors.New("route down: key sk-secret")}
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	w.Decide = d.decide
	return g, ledger, w, d
}

// m7: an hour of decision calls that all fail alarms once, by its own words, and the summary
// carries the class of the failure and none of its text.
func TestAnHourOfFailingDecisionCallsAlarmsOnce(t *testing.T) {
	now := fixedNow()
	_, ledger, w, _ := failingModel(now)
	out, err := tickAt(w, now)
	if !errors.Is(err, ErrUnreachable) || out.Notice != "" || !strings.Contains(out.Summary, "model=unreachable") || strings.Contains(out.Summary, "secret") {
		t.Fatalf("first tick: %+v, %v", out, err)
	}
	if ledger.verdicts()["1"] != VerdictUnjudged {
		t.Fatalf("a mail the model could not judge was settled: %v", ledger.verdicts())
	}
	if out, err = tickAt(w, now.Add(30*time.Minute)); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
		t.Fatalf("30 min: %+v, %v", out, err)
	}
	if out, err = tickAt(w, now.Add(time.Hour)); err != nil || out.Notice != modelAlarm {
		t.Fatalf("1 h: %+v, %v", out, err)
	}
	if out, err = tickAt(w, now.Add(65*time.Minute)); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
		t.Fatalf("65 min: %+v, %v", out, err)
	}
}

// One answer in the tick is a model that works: the mail it failed on waits, and nothing is failing.
func TestAModelThatAnswersOnceIsNotFailing(t *testing.T) {
	now := fixedNow()
	g, ledger, w, d := failingModel(now)
	g.inbox["a1"] = append(g.inbox["a1"], row("2", "a1", "eve@y.it", now.Add(-3*time.Minute)))
	g.read["2"] = map[string]any{"id": "2", "from": map[string]any{"name": "Eve", "email": "eve@y.it"}, "subject": "x", "body": "ciao"}
	d.failAt, d.err = 2, errors.New("one bad answer")
	if _, err := tickAt(w, now); err != nil || !ledger.failing.IsZero() {
		t.Fatalf("err %v, failing %v", err, ledger.failing)
	}
}

// A failed tag pass is due again in an hour, not at the next tick.
func TestAFailedTagPassIsNotRetriedEveryTick(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.failAll = true
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	w.Decide = (&fakeDecider{}).decide
	out, err := w.Tick(context.Background(), tickOwner)
	if err != nil || !strings.Contains(out.Summary, "tags=failed") || len(ledger.deferred) != 1 || !ledger.deferred[0].Equal(now.Add(time.Hour)) {
		t.Fatalf("outcome %+v, err %v, deferred %v", out, err, ledger.deferred)
	}
}

// m1: a pass that hangs ends at its own bound instead of eating the tick.
func TestATagPassThatHangsEndsAtItsBound(t *testing.T) {
	old := tagPassBudget
	tagPassBudget = 20 * time.Millisecond
	t.Cleanup(func() { tagPassBudget = old })
	now := fixedNow()
	g := tickWorld(now)
	w := tickWatch(g, &fakeCRM{}, newFakeLedger(), now)
	w.Decide = (&fakeDecider{}).decide
	w.Mail = callerFunc(func(ctx context.Context, tool string, args map[string]any) (string, error) {
		if args["folder_id"] == "all" {
			<-ctx.Done()
			return "", ctx.Err()
		}
		return g.Call(ctx, tool, args)
	})
	start := time.Now()
	out, err := w.Tick(context.Background(), tickOwner)
	if err != nil || !strings.Contains(out.Summary, "tags=failed") || time.Since(start) > 5*time.Second {
		t.Fatalf("outcome %+v, err %v, took %v", out, err, time.Since(start))
	}
}

// m1: the tag pass reads in windows, so more than a window's worth of rows never ends in "more than
// 50 pages", and a mail on a window's edge is read once.
func TestTaggedReadsInWindowsAndOnceEach(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	ids := map[int]string{1: "t1", 14: "t14", 15: "t15", 28: "t28", 29: "t29", 59: "t59"}
	for days, id := range ids {
		g.all = append(g.all, row(id, "a1", "bob@x.it", now.Add(-time.Duration(days)*24*time.Hour), "avviso"))
	}
	got, err := Tagged(context.Background(), g, "avviso", now.Add(-60*24*time.Hour), now)
	if err != nil || len(got) != len(ids) {
		t.Fatalf("got %d, err %v", len(got), err)
	}
	if g.allReads < 2 {
		t.Fatalf("read in %d windows", g.allReads)
	}
}
