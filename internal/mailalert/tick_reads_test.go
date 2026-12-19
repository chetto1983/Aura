package mailalert

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	openai "github.com/openai/openai-go/v3"

	"github.com/chetto1983/aura/internal/decide"
)

// flakyGofer fails the first call of each tool, for each account and message, as one dropped
// connection or one 502 would.
type flakyGofer struct {
	*fakeGofer
	failed map[string]bool
}

func (f *flakyGofer) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	key := fmt.Sprint(tool, args["account_id"], args["message_id"], args["offset"])
	if !f.failed[key] {
		f.failed[key] = true
		return "", errors.New("502 Bad Gateway")
	}
	return f.fakeGofer.Call(ctx, tool, args)
}

// T4: one failed read is made once more within the run, so one 502 costs the tick nothing.
func TestOneFailedReadIsMadeOnceMore(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)))
	out, err := tickWatch(g, &fakeCRM{}, newFakeLedger(), now).Tick(context.Background(), tickOwner)
	if err != nil {
		t.Fatal(err)
	}
	want := out.Notice
	g = tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)))
	flaky := &flakyGofer{fakeGofer: g, failed: map[string]bool{}}
	w := tickWatch(g, &fakeCRM{}, newFakeLedger(), now)
	w.Mail = flaky
	out, err = w.Tick(context.Background(), tickOwner)
	if err != nil || out.Notice != want || !strings.HasSuffix(out.Summary, "failing=none") {
		t.Fatalf("notice %q (want %q), summary %q, err %v", out.Notice, want, out.Summary, err)
	}
	if g.calls["list_accounts"] != 1 || g.calls["read_message"] != 1 {
		t.Fatalf("calls that reached Gofer %v: each read once after its one failure", g.calls)
	}
}

// A mount that is not there is not asked again, and neither is a read cut by the run's end.
func TestAReadIsNotRetriedWhenNothingCanAnswer(t *testing.T) {
	calls := 0
	absent := callerFunc(func(context.Context, string, map[string]any) (string, error) {
		calls++
		return "", ErrNotConfigured
	})
	if _, err := mailAccounts(context.Background(), absent); !errors.Is(err, ErrNotConfigured) || calls != 1 {
		t.Fatalf("err %v after %d calls", err, calls)
	}
	ctx, cancel := context.WithCancel(context.Background())
	calls = 0
	ending := callerFunc(func(context.Context, string, map[string]any) (string, error) {
		calls++
		cancel()
		return "", errors.New("connection reset")
	})
	if _, err := mailAccounts(ctx, ending); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("err %v after %d calls", err, calls)
	}
}

// hungAccount never answers a read of one account's inbox, as a Gofer whose sync of it is wedged.
type hungAccount struct {
	*fakeGofer
	account string
}

func (h hungAccount) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	if tool == "list_messages" && args["account_id"] == h.account {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return h.fakeGofer.Call(ctx, tool, args)
}

// T4: an account that hangs is cut at its own timeout and fails alone: the other account's mail is
// still alerted in the run, and only the hung one starts its hour (Ruling 11).
func TestAHungAccountFailsAloneAndTheOthersAreJudged(t *testing.T) {
	old := accountReadTimeout
	accountReadTimeout = 50 * time.Millisecond
	t.Cleanup(func() { accountReadTimeout = old })
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-2*time.Minute)))
	ledger := newFakeLedger()
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	w.Mail = hungAccount{fakeGofer: g, account: "a2"}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	out, err := w.Tick(ctx, tickOwner)
	if err != nil || !strings.Contains(out.Notice, "Bob Rossi <bob@x.it> — Offerta 1") || !strings.Contains(out.Summary, "failing=outlook") {
		t.Fatalf("notice %q, summary %q, err %v", out.Notice, out.Summary, err)
	}
	if _, ok := ledger.accounts.Failing["a2"]; !ok || len(ledger.accounts.Failing) != 1 {
		t.Fatalf("accounts on their own clock: %v", ledger.accounts.Failing)
	}
}

// T4: a decision call the route refuses for one mail, or one 502, does not hold the mails after it
// for a tick: the next mail is asked, and the refused one waits unjudged for the next tick.
func TestOneFailedDecisionDoesNotHoldTheRest(t *testing.T) {
	for _, status := range []int{400, 502} {
		now := fixedNow()
		g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)), row("2", "a1", "eve@y.it", now.Add(-2*time.Minute)),
			row("3", "a1", "eve@y.it", now.Add(-3*time.Minute)))
		ledger := newFakeLedger()
		answers := &fakeDecider{}
		calls := 0
		w := tickWatch(g, &fakeCRM{}, ledger, now)
		w.Decide = func(ctx context.Context, state string, q decide.Question) (decide.Answer, error) {
			if calls++; calls == 1 {
				return decide.Answer{}, fmt.Errorf("choose: %w", &openai.Error{StatusCode: status})
			}
			return answers.decide(ctx, state, q)
		}
		out, err := w.Tick(context.Background(), tickOwner)
		if err != nil || calls != 3 || ledger.calls != 3 || !strings.Contains(out.Summary, "unjudged=1 asked=3 ") {
			t.Fatalf("%d: calls %d, counted %d, summary %q, err %v", status, calls, ledger.calls, out.Summary, err)
		}
		if v := ledger.verdicts(); v["1"] != VerdictUnjudged || v["2"] != VerdictQuiet || v["3"] != VerdictQuiet {
			t.Fatalf("%d: verdicts %v", status, v)
		}
	}
}
