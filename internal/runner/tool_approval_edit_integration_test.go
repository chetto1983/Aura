//go:build db_integration

package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// mailCallArgs is a mail as a model writes it, with what an edit must not touch: a secret, a big
// integer, a zero-width space and a line at the end.
const mailCallArgs = `{"to":"anna@example.com","pin":"segreto-1","thread":12345678901234567890,"body":"Buon\u200bgiorno <Anna>\n","subject":"Offerta"}`

// parkedMail is a conversation whose first round parked the mails of calls, on the real stores.
type parkedMail struct {
	*continuation
	mail   *mailSend
	tokens map[string]string
}

func parkMail(t *testing.T, pool *pgxpool.Pool, calls []llm.ToolCall, rounds ...agenttest.FakeTurn) *parkedMail {
	t.Helper()
	m := &parkedMail{mail: &mailSend{}}
	m.continuation = newContinuation(t, pool, []tools.Tool{m.mail}, calls, rounds...)
	m.tokens = m.park()
	return m
}

func mailCall(id, args string) llm.ToolCall {
	return agenttest.MakeToolCall(id, "mail__send_message", args)
}

// restarted is another process over the same database: its own locks, grants and agents.
func (m *parkedMail) restarted(rounds ...agenttest.FakeTurn) *Runner {
	m.t.Helper()
	r, _, _ := newParkIntegrationRunnerFor(m.t, m.pool, agenttest.NewFakeClient(rounds...), []tools.Tool{m.mail})
	return r
}

func (m *parkedMail) acceptOf(id string, scope gateway.ApprovalScope, edits map[string]string) ResponseInput {
	m.t.Helper()
	return ResponseInput{Action: askuser.ActionAccept, Content: optionValueAs(m.t, ownerCtx(), m.r.pause, m.tokens[id], scope), Edits: edits}
}

// stored is all that a decision may write of one parked call.
type stored struct {
	args, edits                   map[string]any
	fingerprint, brief, status    string
	question, card, answer        string
	resumed, message              bool
	allowedDecisions, contextType string
}

func (m *parkedMail) stored(id string) stored {
	m.t.Helper()
	var s stored
	var args, edits, resumeContext []byte
	asOwner(m.t, m.pool, localIdentityID, func(tx pgx.Tx) error {
		return tx.QueryRow(ownerCtx(), `SELECT a.execute_args, a.operator_edits, a.execute_fingerprint, a.brief, a.status,
				p.question, p.resume_context, coalesce(p.resumed_answer->>'content', ''), p.resumed_at IS NOT NULL,
				p.resume_context->>'allowed_decisions', p.resume_context->>'type'
			FROM aura.tool_approvals a JOIN aura.paused_states p ON p.token = a.pause_token WHERE a.pause_token = $1`, m.tokens[id]).
			Scan(&args, &edits, &s.fingerprint, &s.brief, &s.status, &s.question, &resumeContext, &s.answer, &s.resumed, &s.allowedDecisions, &s.contextType)
	})
	s.args, s.edits = jsonObject(m.t, string(args)), jsonObject(m.t, string(edits))
	card, ok := approvaltext.FromContext(resumeContext)
	if !ok || s.fingerprint != tools.CallFingerprint(args) {
		m.t.Fatalf("the stored card %s or the fingerprint of %s is not valid", resumeContext, args)
	}
	s.card, s.message = card.Params["args"], card.Message
	return s
}

func jsonObject(t *testing.T, raw string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return v
}

// sentOnce fails unless exactly one mail left, with exactly these arguments.
func (m *parkedMail) sentOnce(want map[string]any) {
	m.t.Helper()
	sent := m.mail.calls()
	if len(sent) != 1 || !reflect.DeepEqual(jsonObject(m.t, sent[0]), want) {
		m.t.Fatalf("sent %q, want once %v", sent, want)
	}
}

// What runs is what the card then shows, whole and once, across a restart before the accept and
// another before the run: the edited texts, and every other argument as the model wrote it.
func TestAnEditedAcceptRunsWhatItsCardShows(t *testing.T) {
	pool := migratedRunnerPool(t)
	m := parkMail(t, pool, []llm.ToolCall{mailCall("M", mailCallArgs)})
	parked := m.stored("M")
	const body = "Ciao Anna,\n\nto: altro@example.com\n\"in allegato\" l\u200b'offerta 🙂 \\n </p>\n"

	accept := m.acceptOf("M", gateway.ScopeOnce, map[string]string{"body": body, "subject": "Offerta"})
	if _, err := m.restarted().SubmitAnswer(ownerCtx(), m.tokens["M"], accept); err != nil {
		t.Fatal(err)
	}
	want := jsonObject(t, mailCallArgs)
	want["body"] = body
	got := m.stored("M")
	if !reflect.DeepEqual(got.args, want) || !reflect.DeepEqual(got.edits, map[string]any{"body": body}) || got.fingerprint == parked.fingerprint {
		t.Fatalf("record = %+v, want the body alone edited", got)
	}
	const card = "to: anna@example.com\npin: ••••\nthread: 12345678901234567890\nbody: Ciao Anna,\n  \n  to: altro@example.com\n  \"in allegato\" l'offerta 🙂 \\n </p>\n  \nsubject: Offerta"
	if got.card != card || !strings.HasSuffix(got.question, "\nargs: "+card) || !got.message || !got.resumed {
		t.Fatalf("the card on record = %+v\nwant %s", got, card)
	}
	if got.allowedDecisions != parked.allowedDecisions || got.contextType != parked.contextType || !strings.HasPrefix(got.answer, accept.Content) {
		t.Fatalf("the edit changed more of the pause than its card: %+v, from %+v", got, parked)
	}
	if got.brief == parked.brief || !strings.Contains(got.brief, "Ciao Anna") || strings.Contains(got.brief, "segreto") {
		t.Fatalf("brief = %q, want the text that went out", got.brief)
	}

	runs := m.restarted(agenttest.TextChunks("stop", "done"), agenttest.TextChunks("stop", "done"))
	m.next(runs)
	m.next(runs)
	m.sentOnce(want)
	if s := m.status(m.tokens["M"]); s != string(toolapprovals.StatusDone) {
		t.Fatalf("record = %s, want done: the reservation takes the edited arguments", s)
	}
	// The stored turn is what every later round reads: Aura's note first, and for a person the result alone.
	answers := toolAnswers(t, pool, m.convID, "M")
	note := regexp.MustCompile(`\A<aura_note nonce="[0-9a-f]{16}">The operator edited your message before approving it\. These fields differ from your call:\nbody = "Ciao Anna,[^<\n]*"</aura_note>\n<tool_output `)
	if len(answers) != 1 || !note.MatchString(answers[0]) ||
		strings.Contains(answers[0], "subject = ") || agent.PlainToolOutput(answers[0]) != "sent" {
		t.Fatalf("the model reads %q, want the edited body alone before the result", answers)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM aura.tool_invocations WHERE conversation_id = $1 AND event_kind = 'start' AND tool_name = 'mail__send_message'`, m.convID); n != 1 {
		t.Fatalf("reservations = %d, want 1", n)
	}
}

// Texts equal to the call's own are a plain accept.
func TestAnAcceptWithTheSameTextsEditsNothing(t *testing.T) {
	m := parkMail(t, migratedRunnerPool(t), []llm.ToolCall{mailCall("M", mailCallArgs)}, agenttest.TextChunks("stop", "done"))
	before := m.stored("M")
	if _, err := m.r.SubmitAnswer(ownerCtx(), m.tokens["M"], m.acceptOf("M", gateway.ScopeOnce, map[string]string{"body": "Buon\u200bgiorno <Anna>\n", "subject": "Offerta"})); err != nil {
		t.Fatal(err)
	}
	after := m.stored("M")
	before.status, before.resumed, before.answer = after.status, after.resumed, after.answer
	if !reflect.DeepEqual(before, after) || len(after.edits) != 0 {
		t.Fatalf("record = %+v, want it as it was, %+v", after, before)
	}
	m.next(m.r)
	m.sentOnce(jsonObject(t, mailCallArgs))
}

// A refused edit decides nothing: the card waits as it was, and a plain accept, Telegram's, then
// sends the model's own text.
func TestARefusedEditLeavesTheCardWaiting(t *testing.T) {
	pool := migratedRunnerPool(t)
	m := parkMail(t, pool, []llm.ToolCall{mailCall("M", mailCallArgs), callG}, agenttest.TextChunks("stop", "done"))
	before := m.stored("M")
	accept := func(id string, edits map[string]string) ResponseInput {
		return m.acceptOf(id, gateway.ScopeAlways, edits)
	}
	for name, c := range map[string]struct {
		id     string
		resp   ResponseInput
		field  string
		reason toolapprovals.EditReason
	}{
		"an argument nobody declared": {"M", accept("M", map[string]string{"thread": "1", "body": "x"}), "thread", toolapprovals.EditNotEditable},
		"an argument the call omits":  {"M", accept("M", map[string]string{"html_body": "x"}), "html_body", toolapprovals.EditNotEditable},
		"a recipient":                 {"M", accept("M", map[string]string{"to": "altro@example.com"}), "to", toolapprovals.EditNotEditable},
		"a secret":                    {"M", accept("M", map[string]string{"pin": "2"}), "pin", toolapprovals.EditNotEditable},
		"a blank text":                {"M", accept("M", map[string]string{"subject": "ok", "body": " \u200b\n"}), "body", toolapprovals.EditEmpty},
		"a NUL":                       {"M", accept("M", map[string]string{"body": "a\x00"}), "body", toolapprovals.EditNotText},
		"a text too long":             {"M", accept("M", map[string]string{"body": strings.Repeat("a", 256<<10)}), "body", toolapprovals.EditTooLong},
		"a call that is no message":   {"G", accept("G", map[string]string{"name": "x"}), "name", toolapprovals.EditNotEditable},
		"a decline":                   {"M", ResponseInput{Action: askuser.ActionDecline, Edits: map[string]string{"body": "x"}}, "body", toolapprovals.EditNotEditable},
		"a cancel":                    {"M", ResponseInput{Action: askuser.ActionCancel, Edits: map[string]string{"body": "x"}}, "body", toolapprovals.EditNotEditable},
	} {
		_, err := m.r.SubmitAnswer(ownerCtx(), m.tokens[c.id], c.resp)
		refused, ok := errors.AsType[*toolapprovals.EditError](err)
		if !ok || refused.Field != c.field || refused.Reason != c.reason {
			t.Errorf("%s: err = %v, want %s refused as %s", name, err, c.field, c.reason)
		}
	}
	if after := m.stored("M"); !reflect.DeepEqual(before, after) || after.resumed {
		t.Fatalf("the refused edits left %+v, want %+v", after, before)
	}
	m.answer(m.r, m.tokens["M"], askuser.ActionAccept)
	m.answer(m.r, m.tokens["G"], askuser.ActionDecline)
	m.next(m.r)
	m.sentOnce(jsonObject(t, mailCallArgs))
}

// A question of the model's own takes no edits.
func TestAQuestionTakesNoEdits(t *testing.T) {
	pool := migratedRunnerPool(t)
	r, _, convID := newParkIntegrationRunnerFor(t, pool, agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("Q", "ask_user", `{"question":"Quale città?","kind":"clarification"}`))), nil)
	if _, err := drain(r.Turn(ownerCtx(), convID, new("meteo"))); err != nil {
		t.Fatal(err)
	}
	pending, err := r.PendingFor(ownerCtx(), convID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	_, err = r.SubmitAnswer(ownerCtx(), pending[0].Token, ResponseInput{Action: askuser.ActionAccept, Content: "Roma", Edits: map[string]string{"question": "x"}})
	if !errors.Is(err, toolapprovals.ErrInvalidEdit) {
		t.Fatalf("err = %v, want the edits refused", err)
	}
	if _, err := r.SubmitAnswer(ownerCtx(), pending[0].Token, ResponseInput{Action: askuser.ActionAccept, Content: "Roma"}); err != nil {
		t.Fatalf("the question after the refusal: %v", err)
	}
}

// A failure after a decision undoes it with its edit: of two mails accepted together, the second
// one's refused edit leaves the first as it was.
func TestAFailureAfterAnEditedDecisionUndoesIt(t *testing.T) {
	m := parkMail(t, migratedRunnerPool(t), []llm.ToolCall{mailCall("A", mailCallArgs), mailCall("B", `{"to":"b@example.com","body":"b"}`)})
	beforeA, beforeB := m.stored("A"), m.stored("B")
	for _, bad := range []string{"A", "B"} {
		answers := map[string]ResponseInput{}
		for _, id := range []string{"A", "B"} {
			edits := map[string]string{"body": "Nuovo"}
			if id == bad {
				edits = map[string]string{"body": " "}
			}
			answers[m.tokens[id]] = m.acceptOf(id, gateway.ScopeOnce, edits)
		}
		if _, err := m.r.SubmitAnswers(ownerCtx(), answers); !errors.Is(err, toolapprovals.ErrInvalidEdit) {
			t.Fatalf("bad %s: err = %v, want the edit refused", bad, err)
		}
		if a, b := m.stored("A"), m.stored("B"); !reflect.DeepEqual(a, beforeA) || !reflect.DeepEqual(b, beforeB) {
			t.Fatalf("bad %s: left %+v and %+v", bad, a, b)
		}
	}
}

// An edited accept against every other end of the card, each from a process of its own. One wins
// whole: the record and its card hold the edit exactly when the edited accept went through, and
// the one that lost is told the card is gone.
func TestAnEditedAcceptRacesEveryOtherAnswer(t *testing.T) {
	pool := migratedRunnerPool(t)
	const body = "Testo della persona"
	for name, other := range map[string]func(m *parkedMail, r *Runner) error{
		"a plain accept": func(m *parkedMail, r *Runner) error {
			_, err := r.SubmitAnswer(ownerCtx(), m.tokens["M"], m.acceptOf("M", gateway.ScopeOnce, nil))
			return err
		},
		"another edit": func(m *parkedMail, r *Runner) error {
			_, err := r.SubmitAnswer(ownerCtx(), m.tokens["M"], m.acceptOf("M", gateway.ScopeOnce, map[string]string{"subject": "Altro"}))
			return err
		},
		"a decline": func(m *parkedMail, r *Runner) error {
			_, err := r.SubmitAnswer(ownerCtx(), m.tokens["M"], ResponseInput{Action: askuser.ActionDecline})
			return err
		},
		"a cancel": func(m *parkedMail, r *Runner) error {
			_, err := r.SubmitAnswer(ownerCtx(), m.tokens["M"], ResponseInput{Action: askuser.ActionCancel})
			return err
		},
		"an expiry": func(_ *parkedMail, r *Runner) error {
			_, err := r.ExpirePendingApprovals(ownerCtx(), time.Now().Add(time.Hour), 100)
			return err
		},
	} {
		for _, editFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, the edit first %v", name, editFirst), func(t *testing.T) {
				m := parkMail(t, pool, []llm.ToolCall{mailCall("M", mailCallArgs)}, agenttest.TextChunks("stop", "done"))
				parked, second := m.stored("M"), m.restarted()
				accept := m.acceptOf("M", gateway.ScopeOnce, map[string]string{"body": body})
				var editErr, otherErr error
				edit := func() { _, editErr = m.r.SubmitAnswer(ownerCtx(), m.tokens["M"], accept) }
				answer := func() { otherErr = other(m, second) }
				if editFirst {
					m.race(edit, answer)
				} else {
					m.race(answer, edit)
				}
				if otherErr != nil && !errors.Is(otherErr, askuser.ErrPauseNotFound) {
					t.Fatalf("the other answer: %v", otherErr)
				}
				got := m.stored("M")
				if editFirst {
					if editErr != nil || got.edits["body"] != body || got.args["body"] != body || !strings.Contains(got.card, body) || got.args["subject"] != "Offerta" {
						t.Fatalf("the edited accept: %v, and the record holds %+v", editErr, got)
					}
				} else {
					if !errors.Is(editErr, askuser.ErrPauseNotFound) || got.edits["body"] != nil || strings.Contains(got.card, body) {
						t.Fatalf("the edited accept: %v, want its card gone; the record holds %+v", editErr, got)
					}
					if len(got.edits) == 0 && (!reflect.DeepEqual(got.args, parked.args) || got.card != parked.card || got.question != parked.question || got.brief != parked.brief) {
						t.Fatalf("the loser changed the record: %+v, from %+v", got, parked)
					}
				}
				m.next(m.r)
				if got.status == string(toolapprovals.StatusAccepted) {
					m.sentOnce(got.args)
				} else if sent := m.mail.calls(); len(sent) != 0 {
					t.Fatalf("sent %q with the record %s", sent, got.status)
				}
			})
		}
	}
}

// race runs two answers to the card M so that both are in their decision when the first takes it:
// the record stays locked until the first waits for it, and then the second behind the first.
func (m *parkedMail) race(first, second func()) {
	m.t.Helper()
	var answers sync.WaitGroup
	asOwner(m.t, m.pool, localIdentityID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ownerCtx(), `SELECT 1 FROM aura.tool_approvals WHERE pause_token = $1 FOR UPDATE`, m.tokens["M"]); err != nil {
			return err
		}
		for i, answer := range []func(){first, second} {
			answers.Go(answer)
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
				var waiting int
				if err := m.pool.QueryRow(ownerCtx(), `SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a USING (pid)
					WHERE NOT l.granted AND a.datname = current_database()`).Scan(&waiting); err != nil {
					return err
				}
				if waiting > i {
					break
				}
				if time.Now().After(deadline) {
					return fmt.Errorf("answer %d never reached the record", i+1)
				}
			}
		}
		return nil
	})
	answers.Wait()
}

// A longer permission given with an edit covers the tool, not the text: the next mail leaves with
// the model's own words and no card.
func TestALongerPermissionDoesNotKeepTheEdit(t *testing.T) {
	const second = `{"to":"bruno@example.com","body":"Secondo"}`
	m := parkMail(t, migratedRunnerPool(t), []llm.ToolCall{mailCall("M", mailCallArgs)},
		agenttest.ToolCallTurn(mailCall("N", second)), agenttest.TextChunks("stop", "done"))
	if _, err := m.r.SubmitAnswer(ownerCtx(), m.tokens["M"], m.acceptOf("M", gateway.ScopeSession, map[string]string{"body": "Nuovo"})); err != nil {
		t.Fatal(err)
	}
	if got := readRecord(t, m.pool, m.tokens["M"]).scope; got != string(gateway.ScopeSession) {
		t.Fatalf("scope = %s, want session", got)
	}
	m.next(m.r)
	first := jsonObject(t, mailCallArgs)
	first["body"] = "Nuovo"
	sent := m.mail.calls()
	if len(sent) != 2 || !reflect.DeepEqual(jsonObject(t, sent[0]), first) || !reflect.DeepEqual(jsonObject(t, sent[1]), jsonObject(t, second)) {
		t.Fatalf("sent %q, want the edited mail, then the model's own", sent)
	}
}
