package mailalert

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"
)

// Ruling 4: a person without the CRM module is judged on what they have. A CRM that answers
// "not configured" gives no CRM facts, and is asked once per tick, not once per mail.
func TestTickJudgesWithoutACRMItDoesNotHave(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)), row("2", "a1", "eve@y.it", now.Add(-3*time.Minute)))
	crm := &fakeCRM{err: fmt.Errorf("search: %w", gofermail.ErrNotConfigured)}
	ledger := newFakeLedger()
	out, err := tickWatch(g, crm, ledger, now).Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != "📬 Gmail · Bob Rossi <bob@x.it> — Offerta 1\nle hai già scritto" {
		t.Fatalf("notice %q, err %v", out.Notice, err)
	}
	if got := ledger.verdicts(); got["1"] != VerdictAlerted || got["2"] != VerdictQuiet {
		t.Fatalf("verdicts = %v", got)
	}
	if len(crm.seen) != 1 {
		t.Fatalf("an absent CRM was asked %d times in one tick", len(crm.seen))
	}
}

// A CRM that is there and fails still leaves the mail for the next tick, and counts for the clock.
func TestACRMThatFailsIsNotAnAbsentCRM(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)))
	ledger := newFakeLedger()
	out, err := tickWatch(g, &fakeCRM{err: errors.New("crm down")}, ledger, now).Tick(context.Background(), tickOwner)
	if !errors.Is(err, ErrUnreachable) || ledger.cause != causeContext || out.Notice != "" || len(ledger.rows) != 1 || ledger.verdicts()["1"] != VerdictUnjudged {
		t.Fatalf("notice %q, rows %v, err %v", out.Notice, ledger.rows, err)
	}
}

func TestTheCRMSearcherSaysWhenItHasNoMount(t *testing.T) {
	absent := callerFunc(func(context.Context, string, map[string]any) (string, error) {
		return "", fmt.Errorf("mount: %w", gofermail.ErrNotConfigured)
	})
	if _, _, err := (CRMSearcher{Caller: absent}).Lookup(context.Background(), "bob@x.it"); !errors.Is(err, gofermail.ErrNotConfigured) {
		t.Fatalf("err = %v", err)
	}
	down := callerFunc(func(context.Context, string, map[string]any) (string, error) {
		return "", errors.New("crm down")
	})
	if _, _, err := (CRMSearcher{Caller: down}).Lookup(context.Background(), "bob@x.it"); err == nil || errors.Is(err, gofermail.ErrNotConfigured) {
		t.Fatalf("err = %v", err)
	}
}

type callerFunc func(ctx context.Context, tool string, args map[string]any) (string, error)

func (f callerFunc) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	return f(ctx, tool, args)
}

// I2: Postgres text refuses U+0000, and the tick writes all its rows or none, so one such byte in
// a subject would fail every tick for two days. A control rune is dropped; a line break splits.
func TestReadTextDropsControlCharacters(t *testing.T) {
	g := twoAccounts()
	g.read = map[string]map[string]any{"1": {
		"id": "1", "from": map[string]any{"name": "Bo\u0000b", "email": "bob@x.it"},
		"subject": "Off\u0000erta\u0007 \u001b[31m", "body": "Ciao\u0000 a\ntutti\u0085",
	}}
	got, err := ReadText(context.Background(), g, Mail{Account: "a1", ID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if got.From != "Bob <bob@x.it>" || got.Subject != "Offerta [31m" || got.Lead != "Ciao a tutti" {
		t.Fatalf("text = %+v", got)
	}
}

// I4: an account the alerts never saw is settled the first time a tick reads it, as the switch
// settles the others: its two days are a backlog, not news.
func TestTickMarksANewAccountSeenInsteadOfJudgingIt(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)))
	g.inbox["a2"] = []map[string]any{row("9", "a2", "bob@x.it", now.Add(-time.Hour))}
	ledger := newFakeLedger()
	delete(ledger.known, "a2")
	out, err := tickWatch(g, &fakeCRM{}, ledger, now).Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != "📬 Gmail · Bob Rossi <bob@x.it> — Offerta 1\nle hai già scritto" {
		t.Fatalf("notice %q, err %v", out.Notice, err)
	}
	if got := ledger.verdicts(); got["9"] != VerdictSeen || !ledger.known["a2"] {
		t.Fatalf("verdicts %v, known %v", got, ledger.known)
	}
	if g.calls["read_message"] != 1 {
		t.Fatalf("the new account's mail was read: %v", g.calls)
	}

	g.inbox["a2"] = append(g.inbox["a2"], row("10", "a2", "bob@x.it", now.Add(4*time.Minute)))
	g.read["10"] = map[string]any{"id": "10", "from": map[string]any{"name": "Bob Rossi", "email": "bob@x.it"}, "subject": "Nuova"}
	out, err = tickWatch(g, &fakeCRM{}, ledger, now.Add(5*time.Minute)).Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != "📬 Microsoft · Bob Rossi <bob@x.it> — Nuova\nle hai già scritto" {
		t.Fatalf("the account's next mail: notice %q, err %v", out.Notice, err)
	}
}

// An account that cannot be learned would be settled again at every tick, its news with it: the
// tick fails before it tells anything, and its rows go with the account or not at all, so a crash
// between the two cannot lose the account's next mail.
func TestATickThatCannotLearnAnAccountTellsNothing(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)))
	g.inbox["a2"] = []map[string]any{row("9", "a2", "eve@y.it", now.Add(-3*time.Minute))}
	ledger := newFakeLedger()
	delete(ledger.known, "a2")
	ledger.failLearn = errors.New("postgres is down")
	out, err := tickWatch(g, &fakeCRM{}, ledger, now).Tick(context.Background(), tickOwner)
	if !errors.Is(err, ledger.failLearn) || out.Notice != "" || len(ledger.rows) != 0 || ledger.known["a2"] {
		t.Fatalf("notice %q, err %v, rows %v, known %v", out.Notice, err, ledger.verdicts(), ledger.known)
	}
}

// An account empty at switch-on is known all the same, so its first real mail alerts.
func TestMarkSeenKnowsAnAccountWithAnEmptyInbox(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)))
	ledger := newFakeLedger()
	ledger.known = map[string]bool{}
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	if err := w.MarkSeen(context.Background(), tickOwner); err != nil {
		t.Fatal(err)
	}
	if !ledger.known["a1"] || !ledger.known["a2"] {
		t.Fatalf("known = %v", ledger.known)
	}
	g.inbox["a2"] = []map[string]any{row("2", "a2", "bob@x.it", now.Add(time.Minute))}
	g.read["2"] = map[string]any{"id": "2", "from": map[string]any{"name": "Bob Rossi", "email": "bob@x.it"}, "subject": "Prima"}
	out, err := tickWatch(g, &fakeCRM{}, ledger, now.Add(5*time.Minute)).Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != "📬 Microsoft · Bob Rossi <bob@x.it> — Prima\nle hai già scritto" {
		t.Fatalf("notice %q, err %v", out.Notice, err)
	}
	ledger.failLearn = errors.New("postgres is down")
	if err := w.MarkSeen(context.Background(), tickOwner); !errors.Is(err, ledger.failLearn) {
		t.Fatalf("a switch that could not learn its accounts: %v", err)
	}
}
