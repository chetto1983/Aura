package mailalert

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const (
	mailAlarm   = "Non riesco a leggere la posta dalle 12:00"
	modelAlarm  = "Non riesco a chiedere al modello dalle 12:00"
	oneAlertFor = "📬 Gmail · Bob Rossi <bob@x.it> — Offerta 1\nle hai già scritto"
)

// accountAlarm is what an account that has not read since 12:00 + since is told as, the hour past.
func accountAlarm(kind, since string) string {
	return "Non riesco a leggere l'account " + kind + " dalle " + since + ": se continua, riautorizzalo in Posta"
}

func tickAt(w *Watch, at time.Time) (Outcome, error) {
	w.Now = func() time.Time { return at }
	return w.Tick(context.Background(), tickOwner)
}

// Review Focus 5 and the operator's ruling of 2026-12-19: Gofer cannot tell an account that needs
// the person from any other failure to read it, so an account that Gofer reports failing says
// nothing at once, the other accounts keep alerting, and after an hour one alarm names it.
func TestFailingAccountAlarmsOnceAfterAnHourOthersStillAlert(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)))
	g.accounts[1]["sync_error"] = "token expired for ada@secret.test"
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	out, err := w.Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != oneAlertFor {
		t.Fatalf("first tick: %q, %v", out.Notice, err)
	}
	if strings.Contains(out.Summary, "secret") || ledger.verdicts()["1"] != VerdictAlerted {
		t.Fatalf("address leaked or the other account did not alert: %q %v", out.Summary, ledger.verdicts())
	}
	for _, after := range []time.Duration{5 * time.Minute, 59*time.Minute + 59*time.Second} {
		if out, err := tickAt(w, now.Add(after)); err != nil || out.Notice != "" {
			t.Fatalf("at %v: %q, %v", after, out.Notice, err)
		}
	}
	g.inbox["a1"] = append([]map[string]any{row("2", "a1", "bob@x.it", now.Add(59*time.Minute))}, g.inbox["a1"]...)
	g.read["2"] = map[string]any{"id": "2", "from": map[string]any{"name": "Bob Rossi", "email": "bob@x.it"}, "subject": "Offerta 2", "body": "ciao"}
	out, err = tickAt(w, now.Add(time.Hour))
	if err != nil || !strings.Contains(out.Notice, "Offerta 2") || !strings.HasSuffix(out.Notice, accountAlarm("Microsoft", "12:00")) {
		t.Fatalf("at 1 h: %q, %v", out.Notice, err)
	}
	if strings.Contains(out.Notice, "secret") {
		t.Fatalf("address leaked: %q", out.Notice)
	}
	for _, after := range []time.Duration{65 * time.Minute, 3 * time.Hour} {
		if out, err := tickAt(w, now.Add(after)); err != nil || out.Notice != "" {
			t.Fatalf("told twice at %v: %q, %v", after, out.Notice, err)
		}
	}
	if !ledger.failing.IsZero() {
		t.Fatal("an account failing started the global clock")
	}
}

// An account that fails to read, not by Gofer's sync_error but by its own read, is the same.
func TestAnAccountWhoseReadFailsAlarmsLikeASyncError(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.failList = map[string]bool{"a2": true}
	w := tickWatch(g, &fakeCRM{}, newFakeLedger(), now)
	if out, err := w.Tick(context.Background(), tickOwner); err != nil || out.Notice != "" {
		t.Fatalf("first: %q, %v", out.Notice, err)
	}
	if out, err := tickAt(w, now.Add(time.Hour)); err != nil || out.Notice != accountAlarm("Microsoft", "12:00") {
		t.Fatalf("1 h: %q, %v", out.Notice, err)
	}
}

// A drop under an hour says nothing, and an account that flaps (fails 30 minutes, reads 5, fails 40)
// never counts its hour across the read.
func TestShortAccountFailureSaysNothing(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	steps := []struct {
		at      time.Duration
		failing bool
	}{{0, true}, {30 * time.Minute, true}, {35 * time.Minute, false}, {36 * time.Minute, true}, {75 * time.Minute, true}, {76 * time.Minute, false}}
	for _, s := range steps {
		if s.failing {
			g.accounts[1]["sync_error"] = "down"
		} else {
			delete(g.accounts[1], "sync_error")
		}
		if out, err := tickAt(w, now.Add(s.at)); err != nil || out.Notice != "" {
			t.Fatalf("at %v: %q, %v", s.at, out.Notice, err)
		}
	}
	if len(ledger.accounts.Failing) != 0 || len(ledger.accounts.Alarmed) != 0 {
		t.Fatalf("an account that reads is still kept: %+v", ledger.accounts)
	}
}

func TestAccountBackCanAlarmAgain(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.accounts[1]["sync_error"] = "down"
	w := tickWatch(g, &fakeCRM{}, newFakeLedger(), now)
	_, _ = w.Tick(context.Background(), tickOwner)
	if out, err := tickAt(w, now.Add(time.Hour)); err != nil || out.Notice != accountAlarm("Microsoft", "12:00") {
		t.Fatalf("first alarm: %q, %v", out.Notice, err)
	}
	delete(g.accounts[1], "sync_error")
	if out, err := tickAt(w, now.Add(70*time.Minute)); err != nil || out.Notice != "" {
		t.Fatalf("back: %q, %v", out.Notice, err)
	}
	g.accounts[1]["sync_error"] = "down again"
	back := now.Add(80 * time.Minute)
	if out, err := tickAt(w, back); err != nil || out.Notice != "" {
		t.Fatalf("second failure at once: %q, %v", out.Notice, err)
	}
	if out, err := tickAt(w, back.Add(time.Hour)); err != nil || out.Notice != accountAlarm("Microsoft", "13:20") {
		t.Fatalf("second alarm: %q, %v", out.Notice, err)
	}
}

// Each account counts its own hour: the one that failed first is named first, the other when its own
// hour is out.
func TestTwoAccountsFailingAtDifferentTimesAreNamedAtTheirOwn(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.accounts[0]["sync_error"] = "down"
	w := tickWatch(g, &fakeCRM{}, newFakeLedger(), now)
	_, _ = w.Tick(context.Background(), tickOwner)
	g.accounts[1]["sync_error"] = "down"
	_, _ = tickAt(w, now.Add(30*time.Minute))
	if out, err := tickAt(w, now.Add(time.Hour)); err != nil || out.Notice != accountAlarm("Gmail", "12:00") {
		t.Fatalf("1 h: %q, %v", out.Notice, err)
	}
	if out, err := tickAt(w, now.Add(90*time.Minute)); err != nil || out.Notice != accountAlarm("Microsoft", "12:30") {
		t.Fatalf("1 h 30: %q, %v", out.Notice, err)
	}
}

// Every account failing is a transient tick with nothing to tell until an hour has run.
func TestEveryAccountFailingIsTransientThenNamedAfterTheHour(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.accounts[0]["sync_error"] = "down"
	g.accounts[1]["sync_error"] = "down"
	w := tickWatch(g, &fakeCRM{}, newFakeLedger(), now)
	if out, err := w.Tick(context.Background(), tickOwner); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
		t.Fatalf("first: %q, %v", out.Notice, err)
	}
	want := accountAlarm("Gmail", "12:00") + "\n" + accountAlarm("Microsoft", "12:00")
	if out, err := tickAt(w, now.Add(time.Hour)); err != nil || out.Notice != want {
		t.Fatalf("1 h: %q, %v", out.Notice, err)
	}
	if out, err := tickAt(w, now.Add(65*time.Minute)); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
		t.Fatalf("told twice: %q, %v", out.Notice, err)
	}
}

// m8: the accounts are kept after the rows are written. A ledger that cannot keep them tells no
// account alarm and does not fail the tick that already wrote its alerts.
func TestAccountsThatCannotBeKeptDoNotHoldBackTheAlerts(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)))
	g.accounts[1]["sync_error"] = "down"
	ledger := newFakeLedger()
	ledger.failFailAccounts = errors.New("postgres down")
	out, err := tickWatch(g, &fakeCRM{}, ledger, now).Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != oneAlertFor {
		t.Fatalf("%q, %v", out.Notice, err)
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

// I3: a Gofer that hangs, accepting the call and never answering, ends every read at the run's
// deadline. The failure is noted all the same, and the alarm comes after the hour.
func TestAHungGoferStillAlarmsAfterTheHour(t *testing.T) {
	for name, hangs := range map[string]func(tool string, args map[string]any) bool{
		"the list of accounts": func(tool string, _ map[string]any) bool { return tool == "list_accounts" },
		"every inbox":          func(tool string, _ map[string]any) bool { return tool == "list_messages" },
	} {
		t.Run(name, func(t *testing.T) {
			now := fixedNow()
			g := tickWorld(now)
			ledger := newFakeLedger()
			w := tickWatch(g, &fakeCRM{}, ledger, now)
			w.Mail = callerFunc(func(ctx context.Context, tool string, args map[string]any) (string, error) {
				if hangs(tool, args) {
					<-ctx.Done()
					return "", ctx.Err()
				}
				return g.Call(ctx, tool, args)
			})
			hungTick := func(at time.Time) (Outcome, error) {
				w.Now = func() time.Time { return at }
				ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
				defer cancel()
				return w.Tick(ctx, tickOwner)
			}
			if _, err := hungTick(now); !errors.Is(err, ErrUnreachable) || ledger.failing.IsZero() {
				t.Fatalf("first: %v, failing since %v", err, ledger.failing)
			}
			if out, err := hungTick(now.Add(30 * time.Minute)); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
				t.Fatalf("30 min: %q, %v", out.Notice, err)
			}
			if out, err := hungTick(now.Add(time.Hour)); err != nil || out.Notice != mailAlarm {
				t.Fatalf("1 h: %q, %v", out.Notice, err)
			}
			if out, err := hungTick(now.Add(65 * time.Minute)); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
				t.Fatalf("told twice: %q, %v", out.Notice, err)
			}
		})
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
	if out, err := tickAt(restarted, now.Add(61*time.Minute)); err != nil || out.Notice != "Non riesco a leggere la posta dalle 12:00" {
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
	if out, err := tickAt(w, back.Add(time.Hour)); err != nil || out.Notice != "Non riesco a leggere la posta dalle 13:20" {
		t.Fatalf("a later failure did not alarm again: %q, %v", out.Notice, err)
	}
}

// m4: the alarm says since when, in the person's zone, with the day when it is not today's.
func TestTheAlarmSaysSinceWhenInThePersonsZone(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now)
	g.failAccounts = true
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip("no tzdata")
	}
	w := tickWatch(g, &fakeCRM{}, newFakeLedger(), now)
	w.Zone = func(context.Context, string) *time.Location { return rome }
	_, _ = tickAt(w, now)
	if out, _ := tickAt(w, now.Add(time.Hour)); out.Notice != "Non riesco a leggere la posta dalle 13:00" {
		t.Fatalf("same day: %q", out.Notice)
	}
	if got := sinceText(now, now.Add(20*time.Hour), rome); got != "dal 16/12 alle 13:00" {
		t.Fatalf("another day: %q", got)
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

// m7 of Task 2: an hour of decision calls that all fail alarms once, by its own words, and the
// summary carries the class of the failure and none of its text.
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

// m1 of Task 2: a pass that hangs ends at its own bound instead of eating the tick.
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

// m5: a pass that reaches its budget keeps what it read: the first mail's text and its mark are
// written, and only the mail it did not reach is left for the next pass.
func TestATagPassThatReachesItsBudgetKeepsWhatItRead(t *testing.T) {
	old := tagPassBudget
	tagPassBudget = 100 * time.Millisecond
	t.Cleanup(func() { tagPassBudget = old })
	now := fixedNow()
	g := tickWorld(now)
	g.all = []map[string]any{
		row("t1", "a1", "bob@x.it", now.Add(-10*24*time.Hour), "avviso"),
		row("t2", "a1", "eve@y.it", now.Add(-11*24*time.Hour), "avviso"),
	}
	g.read["t1"] = map[string]any{"id": "t1", "from": map[string]any{"name": "Bob", "email": "bob@x.it"}, "subject": "Uno", "body": "ciao"}
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	w.Decide = (&fakeDecider{}).decide
	w.Mail = callerFunc(func(ctx context.Context, tool string, args map[string]any) (string, error) {
		if tool == "read_message" && args["message_id"] == "t2" {
			<-ctx.Done()
			return "", ctx.Err()
		}
		return g.Call(ctx, tool, args)
	})
	out, err := w.Tick(context.Background(), tickOwner)
	if err != nil || !strings.Contains(out.Summary, "tags=partial") {
		t.Fatalf("outcome %+v, err %v", out, err)
	}
	kept, ok := ledger.rows[Key{Account: "a1", MessageID: "t1"}]
	if !ok || kept.Text.Subject != "Uno" || !ledger.tagged[Key{Account: "a1", MessageID: "t1"}] {
		t.Fatalf("what the pass read was lost: %+v, tagged %v", ledger.rows, ledger.tagged)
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

// m3 and Ruling 13: after a decision call the route fails, the tick asks the model no more: the other
// mails wait unjudged for the next tick, so an outage costs one call per tick, not one per mail. A
// refusal of one mail does not stop it (TestARefusedMailIsSettledByTheBaselineAtOnce).
func TestModelFailureStopsAskingForTheTick(t *testing.T) {
	now := fixedNow()
	var mails []map[string]any
	for _, id := range []string{"1", "2", "3", "4", "5"} {
		mails = append(mails, row(id, "a1", "eve@y.it", now.Add(-time.Duration(len(id)+int(id[0]-'0'))*time.Minute)))
	}
	g := tickWorld(now, mails...)
	d := &fakeDecider{failAt: 1, err: errors.New("route down")}
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	w.Decide = d.decide
	out, err := w.Tick(context.Background(), tickOwner)
	if !errors.Is(err, ErrUnreachable) || d.calls != 1 || ledger.calls != 1 || !strings.Contains(out.Summary, "unjudged=5 asked=1 ") {
		t.Fatalf("calls %d, counted %d, summary %q, err %v", d.calls, ledger.calls, out.Summary, err)
	}
	for id, v := range ledger.verdicts() {
		if v != VerdictUnjudged {
			t.Fatalf("mail %s is %s, want unjudged", id, v)
		}
	}
}
