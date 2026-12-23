//go:build db_integration

package runner

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// A message nothing confirmed is told as such, and the model cannot send to the same person again,
// on any profile, although the operator had edited the first: it gets a refusal and shows no card.
// Once the person writes, it can ask again.
func TestAnUnconfirmedMessageIsNotSentAgain(t *testing.T) {
	pool := migratedRunnerPool(t)
	again := mailCall("M2", `{"to":"Anna@example.com","subject":"Offerta","body":"Buongiorno"}`)
	third := mailCall("M3", `{"to":"anna@example.com","subject":"Offerta","body":"Riprovo"}`)
	for _, profile := range []config.RuntimeProfile{config.ProfileSingleUserHardened, config.ProfileLocalTrusted} {
		t.Run(string(profile), func(t *testing.T) {
			m := parkMail(t, pool, []llm.ToolCall{mailCall("M", mailCallArgs)},
				agenttest.ToolCallTurn(again), agenttest.TextChunks("stop", "I cannot tell"), agenttest.ToolCallTurn(third))
			m.r.gateway = gateway.New(profile, toolinvocations.New(pool))
			m.r.gatewayOwnsToolStarts = m.r.gateway.OwnsToolStartRows()
			m.mail.answer = func(context.Context) error { return io.ErrUnexpectedEOF }
			if _, err := m.r.SubmitAnswer(ownerCtx(), m.tokens["M"], m.acceptOf("M", gateway.ScopeOnce, map[string]string{"body": "Ciao"})); err != nil {
				t.Fatal(err)
			}
			m.next(m.r)
			first, second := toolAnswers(t, pool, m.convID, "M"), toolAnswers(t, pool, m.convID, "M2")
			if len(first) != 1 || !strings.Contains(first[0], `body = "Ciao"`) || !strings.HasSuffix(first[0], tools.UnconfirmedMessage) {
				t.Fatalf("the model reads %q, want the edit and that it may have gone out", first)
			}
			if len(second) != 1 || !strings.Contains(second[0], "may have gone out") || len(m.mail.calls()) != 1 {
				t.Fatalf("the second try reads %q after %d sends, want it refused", second, len(m.mail.calls()))
			}
			if s := m.status(m.tokens["M"]); s != string(toolapprovals.StatusUnknown) {
				t.Fatalf("record = %s, want unknown", s)
			}
			if _, err := drain(m.r.Turn(ownerCtx(), m.convID, new("she got nothing, write again"))); err != nil {
				t.Fatal(err)
			}
			if rec := m.recordOf("M3"); rec.Status != toolapprovals.StatusPending || len(m.mail.calls()) != 1 {
				t.Fatalf("the third try = %s after %d sends, want its card waiting", rec.Status, len(m.mail.calls()))
			}
		})
	}
}

// The accept of a second message to the same person does not outrun the first one's lost answer.
func TestTwoMessagesApprovedTogether(t *testing.T) {
	pool := migratedRunnerPool(t)
	m := parkMail(t, pool, []llm.ToolCall{mailCall("M", mailCallArgs), mailCall("N", `{"to":"anna@example.com","body":"un'altra cosa","subject":"Poi"}`)},
		agenttest.TextChunks("stop", "ok"))
	m.mail.answer = func(context.Context) error { return io.ErrUnexpectedEOF }
	for id := range m.tokens {
		if _, err := m.r.SubmitAnswer(ownerCtx(), m.tokens[id], m.acceptOf(id, gateway.ScopeOnce, nil)); err != nil {
			t.Fatal(err)
		}
	}
	m.next(m.r)
	if a, b := m.status(m.tokens["M"]), m.status(m.tokens["N"]); a != string(toolapprovals.StatusUnknown) || b != string(toolapprovals.StatusNotRun) || len(m.mail.calls()) != 1 {
		t.Fatalf("records %s and %s after %d sends; want unknown and not_run after one", a, b, len(m.mail.calls()))
	}
}
