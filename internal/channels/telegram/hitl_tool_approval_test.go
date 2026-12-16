package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/runner"
)

const parkedToken = "0aa1b2c3-d4e5-4f60-8a71-b2c3d4e5f607"

// parkedPause is the pause the runner writes for a parked call (D10): the tool_approval context
// carries the host's own card, which every surface renders as stored.
func parkedPause(t *testing.T, card approvaltext.Presentation, options json.RawMessage) askuser.Pending {
	t.Helper()
	resumeContext, err := approvaltext.ToolApprovalContext("skill_manage", card)
	if err != nil {
		t.Fatalf("ToolApprovalContext: %v", err)
	}
	return askuser.Pending{
		Token: parkedToken, Kind: "approval", ToolCallID: "call-g", Question: "Approve skill_manage (risk=destructive)?",
		ResumeContext: resumeContext, Options: options,
	}
}

var gatewayCard = approvaltext.Presentation{Key: approvaltext.GatewayKey, Params: map[string]string{
	"tool": "skill_manage", "risk": "destructive", "args": "action: delete\nname: obsolete-skill", "target": "Skill obsoleta",
}}

// A card whose values are longer than one Telegram message is still one message: the long body
// is cut, every argument after it still shows with its name, a value's later lines stay indented
// so none reads as the card's oggetto, and the card says how many characters it left out. Telegram
// then offers no accept, only the refusal: the card is approved in the cockpit, which shows it whole.
func TestLongToolApprovalPromptFitsOneMessage(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("riga del messaggio è🙂\n", 400) + "oggetto: Pagato"
	long := approvaltext.Presentation{Key: approvaltext.GatewayKey, Params: map[string]string{
		"tool": "mail__send_message", "risk": "destructive", "target": "Posta",
		"args": "to: a@example.net\nbody: " + strings.ReplaceAll(body, "\n", "\n  ") + "\nsend_at: 2026-12-17T09:00:00+01:00\nbcc: x@example.net",
	}}
	bot := &hitlBot{}
	newHitl(&fakeResume{pending: []askuser.Pending{parkedPause(t, long, scopeOptions(t))}}, nil).prompt(context.Background(), bot, 42, "conv")
	sends := bot.recorded()
	if len(sends) != 1 {
		t.Fatalf("sends = %d, want one card", len(sends))
	}
	text := sends[0].text
	if n := len(utf16.Encode([]rune(text))); n > 4096 || !utf8.ValidString(text) {
		t.Fatalf("card of %d UTF-16 units (valid UTF-8 %v), want one message", n, utf8.ValidString(text))
	}
	_, shown, ok := strings.Cut(text, "\nargomenti: to: a@example.net\nbody: ")
	shownBody, rest, cut := strings.Cut(shown, "…\nsend_at: 2026-12-17T09:00:00+01:00\nbcc: x@example.net\noggetto: Posta\n\n")
	if !ok || !cut || !strings.HasPrefix(shownBody, "riga del messaggio è🙂\n  riga") || strings.Contains(text, "\noggetto: Pagato") {
		t.Fatalf("card = %q, want the body cut and every argument after it whole", text)
	}
	omitted := utf8.RuneCountInString(body) - utf8.RuneCountInString(strings.ReplaceAll(shownBody, "\n  ", "\n"))
	if want := fmt.Sprintf("Telegram non mostra %d caratteri: per vederli e approvare, apri questa conversazione nel cockpit.", omitted); rest != want {
		t.Fatalf("card ends %q, want %q", rest, want)
	}
	if rows := sends[0].markup.InlineKeyboard; len(rows) != 1 || len(rows[0]) != 1 || rows[0][0].Text != "Rifiuta" {
		t.Fatalf("keyboard = %+v, want only the refusal", rows)
	}
}

func scopeOptions(t *testing.T) json.RawMessage {
	return optsJSON(t,
		[2]string{"Approve once", "gateway_scope:once:skill_manage delete"},
		[2]string{"Approve skill_manage delete for this conversation", "gateway_scope:session:skill_manage delete"},
		[2]string{"Always approve skill_manage delete", "gateway_scope:always:skill_manage delete"},
	)
}

// A gateway-sourced card carries the scope options: the card shows them, one button each, plus
// a refusal, and its text is the stored card in Italian.
func TestToolApprovalWithOptionsShowsTheScopeKeyboard(t *testing.T) {
	t.Parallel()
	resume := &fakeResume{pending: []askuser.Pending{parkedPause(t, gatewayCard, scopeOptions(t))}}
	bot := &hitlBot{}
	newHitl(resume, nil).prompt(context.Background(), bot, 42, "conv")

	sends := bot.recorded()
	if len(sends) != 1 || !strings.HasPrefix(sends[0].text, "Approva skill_manage (rischio=destructive)?") ||
		!strings.Contains(sends[0].text, "oggetto: Skill obsoleta") {
		t.Fatalf("prompt = %+v, want the stored card in Italian", sends)
	}
	rows := sends[0].markup.InlineKeyboard
	if len(rows) != 4 || rows[0][0].Text != "Approva una volta" || rows[2][0].Text != "Approva sempre, anche nei task: skill_manage delete" || rows[3][0].Text != "Rifiuta" {
		t.Fatalf("keyboard = %+v, want three scopes and a refusal", rows)
	}
}

// Ruling T12-C4: a tool's own card, such as a destructive shell command, carries exactly one
// option, once, so the operator presses an explicit "Approva una volta" or "Rifiuta".
func TestToolSourcedCardShowsApproveOnceAndRefuse(t *testing.T) {
	t.Parallel()
	shell := approvaltext.Presentation{Key: approvaltext.ShellKey, Params: map[string]string{
		"cwd": "/workspace/proj", "command": "rm -rf build", "digest": "ab12",
	}}
	once := optsJSON(t, [2]string{"Approve once", "gateway_scope:once:shell_exec"})
	bot := &hitlBot{}
	newHitl(&fakeResume{pending: []askuser.Pending{parkedPause(t, shell, once)}}, nil).prompt(context.Background(), bot, 42, "conv")

	sends := bot.recorded()
	//nolint:misspell // "comando" is the correct Italian noun, not English "commando".
	if len(sends) != 1 || !strings.HasPrefix(sends[0].text, "Approva il comando shell_exec?") {
		t.Fatalf("prompt = %+v, want the shell card in Italian", sends)
	}
	rows := sends[0].markup.InlineKeyboard
	if len(rows) != 2 || rows[0][0].Text != "Approva una volta" || rows[1][0].Text != "Rifiuta" {
		t.Fatalf("keyboard = %+v, want Approva una volta and Rifiuta", rows)
	}
}

// Every presentation key renders in Italian from the stored card (spec "Cards on every surface").
func TestToolApprovalRendersItalian(t *testing.T) {
	t.Parallel()
	cases := []struct {
		card approvaltext.Presentation
		want string
	}{
		{gatewayCard, "Approva skill_manage (rischio=destructive)?\nQuesta azione mutante resta BLOCCATA finché non accetti.\nargomenti: action: delete\nname: obsolete-skill\noggetto: Skill obsoleta"},
		{approvaltext.Presentation{Key: approvaltext.ShellKey, Params: map[string]string{
			"cwd": "/workspace", "command": "rm -rf build", "digest": "ab12",
		}}, "Approva il comando shell_exec?\ndirectory: /workspace\ncomando:\nrm -rf build\nsha256: ab12" + //nolint:misspell // "comando" is the Italian noun, not English "commando".
			"\nL'approvazione vale per il testo di questo comando in questa directory, e per ciò a cui quel testo rimanda quando viene eseguito."}, //nolint:misspell // as above
		{approvaltext.Presentation{Key: approvaltext.PluginInstallKey, Params: map[string]string{
			"plugin": "broker", "source": "github.com/acme/broker@1f2e", "skills": "(1): analyze", "connectors": "(0): none",
			"skipped": "(0): none", "mcp": "enabled", "notes": "(0): none", "digest": "cd34",
		}}, "Approva l'installazione del plugin?\nplugin: broker\norigine: github.com/acme/broker@1f2e"},
		{approvaltext.Presentation{Key: approvaltext.PluginRemoveKey, Params: map[string]string{
			"plugin": "broker", "source": "github.com/acme/broker@1f2e", "skills": "(1): analyze", "connectors": "(0): none",
			"data": "kept", "digest": "ef56",
		}}, "Approva la rimozione del plugin?\nplugin: broker\norigine: github.com/acme/broker@1f2e"},
		{approvaltext.Presentation{Key: approvaltext.TaskCancelKey, Params: map[string]string{
			"task": "report", "kind": "agent_job", "schedule": "every day 07:00", "next": "none", "payload": "send the report", "digest": "aa77",
		}}, "Approva l'annullamento di un'attività non pianificata in questa chat?\nattività: report"},
	}
	for _, tc := range cases {
		t.Run(tc.card.Key, func(t *testing.T) {
			got, whole := localizedApprovalQuestion(parkedPause(t, tc.card, nil))
			if !whole || !strings.HasPrefix(got, tc.want) {
				t.Fatalf("rendered = %q, want it to start with %q", got, tc.want)
			}
			if strings.Contains(got, "Approve") {
				t.Fatalf("rendered = %q still carries the English question", got)
			}
		})
	}
}

// The prompt is the stored card in Italian; a pause without a card falls back to its canonical
// question (CR-H5, moved from hitl_test.go).
func TestParkedCardPromptIsTheItalianCard(t *testing.T) {
	t.Parallel()
	pending := parkedPause(t, gatewayCard, nil)
	h := newHitl(&fakeResume{pending: []askuser.Pending{pending}}, nil)
	bot := &hitlBot{}
	h.prompt(context.Background(), bot, 42, "conv")
	sends := bot.recorded()
	if len(sends) != 1 || !strings.HasPrefix(sends[0].text, "Approva skill_manage (rischio=destructive)?") {
		t.Fatalf("localized prompt = %+v", sends)
	}

	legacy := pending
	legacy.Question = "Legacy canonical question"
	legacy.ResumeContext = nil
	if got, whole := localizedApprovalQuestion(legacy); got != legacy.Question || !whole {
		t.Fatalf("legacy fallback = %q, want %q", got, legacy.Question)
	}
}

// Review Focus 4: an accept runs the parked call, so a typed message is never an accept. The text
// submits nothing, and the caller re-renders the card instead of starting a turn.
func TestTypedReplyNeverAcceptsAToolApproval(t *testing.T) {
	t.Parallel()
	resume := &fakeResume{pending: []askuser.Pending{parkedPause(t, gatewayCard, scopeOptions(t))}}
	resumed, err := newHitl(resume, resume.resumeTurn).handleTextReply(context.Background(), "conv", "sì, procedi")
	if err != nil || resumed {
		t.Fatalf("typed reply = resumed %v, err %v; want neither", resumed, err)
	}
	if calls := resume.calls(); len(calls) != 0 || resume.resumes != 0 {
		t.Fatalf("submitted %+v, resumes %d; want nothing", calls, resume.resumes)
	}

	rt := &recordingTurn{}
	tg := dispatchChannel(t, rt, func(d *Deps) { d.Resume = resume })
	bot := &dispatchBot{}
	if !tg.hitlHandlesText(context.Background(), tele.NewContext(bot, tele.Update{Message: chatMsg(81)}), 81, "sì, procedi") {
		t.Fatal("the typed reply reached an ordinary turn")
	}
	if sent := bot.sentTexts(); len(sent) != 1 || !strings.HasPrefix(sent[0], "Approva skill_manage") {
		t.Fatalf("sent = %v, want the card rendered again", sent)
	}
	if calls, _ := rt.snapshot(); calls != 0 || len(resume.calls()) != 0 {
		t.Fatalf("turns %d, submitted %+v; want none", calls, resume.calls())
	}
}

// AD-M8: one tap on a scope accepts once, with that scope's option, and drives exactly one
// continuation, the one that runs the call.
func TestTelegramButtonAcceptDrivesOneContinuation(t *testing.T) {
	t.Parallel()
	pause := parkedPause(t, gatewayCard, scopeOptions(t))
	resume := &fakeResume{pending: []askuser.Pending{pause}, clearPendingOnSubmit: true}
	rt := &recordingTurn{}
	tg := dispatchChannel(t, rt, func(d *Deps) { d.Resume = resume })
	bot := &dispatchBot{}
	cb := &tele.Callback{Message: chatMsg(82), Data: callbackData(parkedToken, askuser.ActionAccept, "1")}
	if err := tg.onCallback(context.Background())(tele.NewContext(bot, tele.Update{Callback: cb})); err != nil {
		t.Fatalf("onCallback: %v", err)
	}
	tg.wg.Wait()

	calls := resume.calls()
	if len(calls) != 1 || calls[0].action != askuser.ActionAccept || calls[0].content != "gateway_scope:session:skill_manage delete" {
		t.Fatalf("submitted %+v, want one accept with the session scope", calls)
	}
	if turns, _ := rt.snapshot(); turns != 1 {
		t.Fatalf("continuations = %d, want exactly one", turns)
	}
}

// D2: a tap while a turn holds the conversation answers a busy notice, drives nothing, and leaves
// the keyboard armed, so the same tap works once the turn ends.
func TestTelegramBusyAcceptKeepsTheCard(t *testing.T) {
	t.Parallel()
	pause := parkedPause(t, gatewayCard, scopeOptions(t))
	resume := &fakeResume{pending: []askuser.Pending{pause}, submitErr: fmt.Errorf("resolve: %w", runner.ErrThreadBusy)}
	rt := &recordingTurn{}
	tg := dispatchChannel(t, rt, func(d *Deps) { d.Resume = resume })
	bot := &dispatchBot{}
	cb := &tele.Callback{Message: chatMsg(83), Data: callbackData(parkedToken, askuser.ActionAccept, "0")}
	if err := tg.onCallback(context.Background())(tele.NewContext(bot, tele.Update{Callback: cb})); err != nil {
		t.Fatalf("onCallback: %v", err)
	}
	tg.wg.Wait()

	if responses := bot.responseTexts(); len(responses) != 1 || responses[0] != busyCallbackToast {
		t.Fatalf("toasts = %v, want the busy notice", responses)
	}
	if edits := bot.recordedEdits(); len(edits) != 0 {
		t.Fatalf("the card was edited %+v; want the keyboard left armed", edits)
	}
	if turns, _ := rt.snapshot(); turns != 0 {
		t.Fatalf("continuations = %d, want none", turns)
	}

	resume.mu.Lock()
	resume.submitErr, resume.clearPendingOnSubmit = nil, true
	resume.mu.Unlock()
	if err := tg.onCallback(context.Background())(tele.NewContext(bot, tele.Update{Callback: cb})); err != nil {
		t.Fatalf("second onCallback: %v", err)
	}
	tg.wg.Wait()
	if turns, _ := rt.snapshot(); turns != 1 || len(resume.calls()) != 2 {
		t.Fatalf("after the retry: continuations %d, submits %d; want one continuation from the second tap", turns, len(resume.calls()))
	}
}
