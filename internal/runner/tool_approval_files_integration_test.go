//go:build db_integration

package runner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// fileMail is mailSend with a photo, whose content a test changes.
type fileMail struct {
	mailSend
	photo string
}

func (m *fileMail) BindFiles(context.Context, json.RawMessage) (tools.CallFiles, error) {
	file := approvaltext.NewCardFile("photo", "prova.png", []byte(m.photo))
	return tools.CallFiles{Files: []approvaltext.CardFile{file}, Places: [][]any{{"photo"}}, Binding: file.SHA256}, nil
}

func (m *fileMail) ReadCallFile(context.Context, json.RawMessage, int) ([]byte, error) {
	return []byte(m.photo), nil
}

const photoArgs = `{"to":"anna@example.com","subject":"Foto","photo":"/workspace/prova.png"}`

// parkPhoto parks a mail with a photo, and returns the process that will answer it after a restart.
func parkPhoto(t *testing.T) (*continuation, *fileMail, string, *Runner) {
	t.Helper()
	mail := &fileMail{photo: "one"}
	pool := migratedRunnerPool(t)
	c := newContinuation(t, pool, []tools.Tool{mail}, []llm.ToolCall{mailCall("M", photoArgs)})
	token := c.park()["M"]
	return c, mail, token, c.restart(mail)
}

func (c *continuation) restart(mail *fileMail) *Runner {
	r, _, _ := newParkIntegrationRunnerFor(c.t, c.pool, agenttest.NewFakeClient(
		agenttest.TextChunks("stop", "done"), agenttest.TextChunks("stop", "done")), []tools.Tool{mail})
	return r
}

// The tie between a card and its files is on the record: it holds across a restart before the accept and
// another before the run, with the text corrected in between.
func TestTheApprovedFilesAreKeptAcrossARestart(t *testing.T) {
	for name, c := range map[string]struct {
		later string
		want  toolapprovals.Status
	}{"as they were": {"one", toolapprovals.StatusDone}, "changed": {"two", toolapprovals.StatusNotRun}} {
		t.Run(name, func(t *testing.T) {
			conv, mail, token, answers := parkPhoto(t)
			accept := ResponseInput{Action: askuser.ActionAccept, Content: optionValueAs(t, ownerCtx(), conv.r.pause, token, gateway.ScopeOnce),
				Edits: map[string]string{"subject": "Mare"}}
			if _, err := answers.SubmitAnswer(ownerCtx(), token, accept); err != nil {
				t.Fatal(err)
			}
			rec, card := conv.recordOf("M"), approvaltext.Presentation{}
			var context []byte
			asOwner(t, conv.pool, localIdentityID, func(tx pgx.Tx) error {
				return tx.QueryRow(ownerCtx(), `SELECT resume_context FROM aura.paused_states WHERE token = $1`, token).Scan(&context)
			})
			card, _ = approvaltext.FromContext(context)
			if files := approvaltext.Files(card); rec.Binding == "" || len(files) != 1 || card.Params["args"] != "to: anna@example.com\nsubject: Mare" {
				t.Fatalf("binding %q, card %v; want the text corrected around the file", rec.Binding, card.Params)
			}

			mail.photo = c.later
			runs := conv.restart(mail)
			for range 2 {
				if _, err := drain(runs.Turn(ownerCtx(), conv.convID, nil)); err != nil {
					t.Fatal(err)
				}
			}
			answer := strings.Join(toolAnswers(t, conv.pool, conv.convID, "M"), "")
			if sent := len(mail.calls()); conv.status(token) != string(c.want) || sent != map[bool]int{true: 1}[c.want == toolapprovals.StatusDone] {
				t.Fatalf("record %s, sent %d, the model read %q; want %s", conv.status(token), sent, answer, c.want)
			}
			if c.want == toolapprovals.StatusNotRun && !strings.Contains(answer, "the file changed after it was approved; nothing was sent") {
				t.Fatalf("the model read %q", answer)
			}
		})
	}
}

// A card stored before its files were tied to it shows a path, and its accept sends nothing: nobody saw
// what would leave.
func TestACardFromBeforeTheTieSendsNothing(t *testing.T) {
	conv, mail, token, answers := parkPhoto(t)
	asOwner(t, conv.pool, localIdentityID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ownerCtx(), `UPDATE aura.tool_approvals SET review_binding = '' WHERE pause_token = $1`, token)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ownerCtx(), `UPDATE aura.paused_states SET resume_context = resume_context #- '{approval_presentation,params,files}' WHERE token = $1`, token)
		return err
	})
	conv.answer(answers, token, askuser.ActionAccept)
	if _, err := drain(answers.Turn(ownerCtx(), conv.convID, nil)); err != nil {
		t.Fatal(err)
	}
	if s := conv.status(token); len(mail.calls()) != 0 || s != string(toolapprovals.StatusNotRun) {
		t.Fatalf("sent %d, record %s; want nothing sent, not_run", len(mail.calls()), s)
	}
}

// Two accepts of one card at once, and two processes that go on from them: one accept counts and one mail
// leaves.
func TestTwoAcceptsOfOneCardSendItsFileOnce(t *testing.T) {
	conv, mail, token, answers := parkPhoto(t)
	accept := ResponseInput{Action: askuser.ActionAccept, Content: optionValueAs(t, ownerCtx(), conv.r.pause, token, gateway.ScopeOnce)}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, r := range []*Runner{answers, conv.restart(mail)} {
		wg.Go(func() {
			if _, errs[i] = r.SubmitAnswer(ownerCtx(), token, accept); errs[i] == nil {
				_, errs[i] = drain(r.Turn(ownerCtx(), conv.convID, nil))
			}
		})
	}
	wg.Wait()
	if lost := errs[0]; (lost == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs...), askuser.ErrPauseNotFound) {
		t.Fatalf("the accepts ended %v and %v, want one of them refused", errs[0], errs[1])
	}
	if s := conv.status(token); len(mail.calls()) != 1 || s != string(toolapprovals.StatusDone) {
		t.Fatalf("sent %d, record %s; want it sent once", len(mail.calls()), s)
	}
}
