//go:build db_integration

package runner

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// slowMail is an approved, edited mail whose send outlived its window: it is still going in the
// background of m.r, whose turn is over, until end is sent to.
type slowMail struct {
	*parkedMail
	calls *tools.BackgroundCalls
	end   chan error
	since time.Time
}

func sendSlowly(t *testing.T, pool *pgxpool.Pool) *slowMail {
	t.Helper()
	t.Setenv("AURA_LOOP_BACKGROUND_AFTER_SEC", "1")
	m := &slowMail{calls: tools.NewBackgroundCalls(), end: make(chan error, 1), since: time.Now().Add(-time.Minute)}
	m.parkedMail = parkMail(t, pool, []llm.ToolCall{mailCall("M", mailCallArgs)},
		agenttest.TextChunks("stop", "it is on its way"), agenttest.TextChunks("stop", "ok"))
	m.r.backgroundCalls, m.r.previewCap = m.calls, 4096
	m.mail.answer = func(ctx context.Context) error {
		select {
		case err := <-m.end:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	t.Cleanup(func() { _ = m.calls.Stop(context.Background()) })
	if _, err := m.r.SubmitAnswer(ownerCtx(), m.tokens["M"], m.acceptOf("M", gateway.ScopeOnce, map[string]string{"body": "Ciao"})); err != nil {
		t.Fatal(err)
	}
	m.next(m.r)
	answers := toolAnswers(t, pool, m.convID, "M")
	if len(answers) != 1 || !strings.Contains(answers[0], `body = "Ciao"`) || !strings.Contains(answers[0], "in_progress") {
		t.Fatalf("the model reads %q, want the edit and that the send is in progress", answers)
	}
	m.is(toolapprovals.StatusRunning, false)
	return m
}

func (m *slowMail) is(status toolapprovals.Status, failed bool) {
	m.t.Helper()
	if got := m.decidedOf(m.since); got.Status != status || got.Failed != failed {
		m.t.Fatalf("the record reads %s, failed %v; want %s, failed %v", got.Status, got.Failed, status, failed)
	}
}

// ended waits for the record to leave running.
func (m *slowMail) ended() {
	m.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for m.status(m.tokens["M"]) == string(toolapprovals.StatusRunning) {
		if time.Now().After(deadline) {
			m.t.Fatal("the send ended and its record is still running")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A send that goes to the background is not over: nothing closes its record until it ends, nothing
// of the conversation waits for it, and then the record says how it ended.
func TestASendInTheBackgroundClosesWhenItEnds(t *testing.T) {
	pool := migratedRunnerPool(t)
	for name, c := range map[string]struct {
		end    error
		status toolapprovals.Status
		failed bool
	}{
		"it went out": {nil, toolapprovals.StatusDone, false},
		"it was refused": {mcp.DecodeToolCallError("wa", "send_message",
			`{"outcome": "rejected", "code": "not_connected", "message": "Nothing was sent: WhatsApp is not connected.", "effect": "none"}`), toolapprovals.StatusDone, true},
		"nobody can tell": {errors.New("EOF"), toolapprovals.StatusUnknown, false},
	} {
		t.Run(name, func(t *testing.T) {
			m := sendSlowly(t, pool)
			if wait, err := m.r.steersMustWait(ownerCtx(), m.convID); err != nil || wait {
				t.Fatalf("the conversation waits for the send: %v, %v", wait, err)
			}
			if n, err := m.r.settleStaleRecords(ownerCtx(), time.Now()); err != nil || n != 0 {
				t.Fatalf("the sweep settled %d, %v", n, err)
			}
			before := len(m.client.RecordedRequests())
			if _, err := drain(m.r.Turn(ownerCtx(), m.convID, new("and now?"))); err != nil || len(m.client.RecordedRequests()) == before {
				t.Fatalf("a message during the send did not reach the model: %v", err)
			}
			m.is(toolapprovals.StatusRunning, false)

			m.end <- c.end
			m.ended()
			m.is(c.status, c.failed)
			if answers := toolAnswers(t, pool, m.convID, "M"); len(answers) != 1 || len(m.mail.calls()) != 1 {
				t.Fatalf("answers %q, sends %q; want one of each", answers, m.mail.calls())
			}
		})
	}
}

// A process that stops cuts the send, and one that dies leaves it: either way it may have gone out.
func TestASendCutInTheBackgroundIsUnknown(t *testing.T) {
	pool := migratedRunnerPool(t)
	for name, cut := range map[string]func(*slowMail) (int, error){
		"the process stops": func(m *slowMail) (int, error) { return 1, m.calls.Stop(ownerCtx()) },
		"the process died, the sweep finds it": func(m *slowMail) (int, error) {
			return m.restarted().settleStaleRecords(ownerCtx(), time.Now())
		},
		"the process died, a message finds it": func(m *slowMail) (int, error) {
			_, err := drain(m.restarted(agenttest.TextChunks("stop", "ok")).Turn(ownerCtx(), m.convID, new("and now?")))
			return 1, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := sendSlowly(t, pool)
			if n, err := cut(m); err != nil || n != 1 {
				t.Fatalf("settled %d, %v; want the send's record", n, err)
			}
			m.is(toolapprovals.StatusUnknown, false)
			if answers := toolAnswers(t, pool, m.convID, "M"); len(answers) != 1 {
				t.Fatalf("answers %q, want no second one", answers)
			}
		})
	}
}

// A process that dies during the send leaves no result: the model reads what the person changed and
// that the message may have gone out, and an export keeps the edit.
func TestACrashDuringAnEditedSend(t *testing.T) {
	pool := migratedRunnerPool(t)
	m := parkMail(t, pool, []llm.ToolCall{mailCall("M", mailCallArgs)})
	if _, err := m.r.SubmitAnswer(ownerCtx(), m.tokens["M"], m.acceptOf("M", gateway.ScopeOnce, map[string]string{"body": "Ciao"})); err != nil {
		t.Fatal(err)
	}
	if err := m.store.Transition(ownerCtx(), localIdentityID, m.recordOf("M").ID, toolapprovals.StatusAccepted, toolapprovals.StatusRunning); err != nil {
		t.Fatal(err)
	}
	m.next(m.restarted(agenttest.TextChunks("stop", "ok")))
	answers := toolAnswers(t, pool, m.convID, "M")
	if len(answers) != 1 || !strings.HasPrefix(answers[0], "<aura_note ") || !strings.HasSuffix(answers[0], tools.UnconfirmedMessage) {
		t.Fatalf("the model reads %q, want the edit and then that it may have gone out", answers)
	}
	if kept := agent.ToolOutputWithEdits(answers[0]); !strings.Contains(kept, `body = "Ciao"`) || strings.Contains(kept, "aura_note") {
		t.Fatalf("an export keeps %q, want the edit in plain words", kept)
	}
	if len(m.mail.calls()) != 0 || m.status(m.tokens["M"]) != string(toolapprovals.StatusUnknown) {
		t.Fatalf("sent %q, record %s; want nothing run again and the record unknown", m.mail.calls(), m.status(m.tokens["M"]))
	}
}
