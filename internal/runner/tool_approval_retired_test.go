package runner

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/askuser"
)

const retiredText = "This approval came from an earlier version of Aura and was not carried over: the call was not run. Call the tool again if it is still needed."

// D15, AD-M5: a gateway_approval pause minted before the upgrade has no challenge left to
// answer, so whatever the operator answered it resolves expired with the legacy text, which the
// model reads without the visible-reply suffix. The expiry sweep's claim reads the same. A
// cancel is not an answer to the pause: it ends the turn.
func TestRetiredGatewayChallengeResolvesExpired(t *testing.T) {
	assertRetiredChallengeResolvesExpired(t,
		json.RawMessage(`{"type":"gateway_approval","tool":"skill_manage","tier":"destructive","args_sha256":"f4","tool_call_id":"call-g"}`),
		"Approve skill_manage (risk=destructive)?\nThis mutating action is WITHHELD until you accept.\nargs: action, name",
		"gateway_scope:session:skill_manage delete")
}

// D15, Task 12: the shell's relayed challenge is retired with its store, so a
// shell_exec_approval pause left from before the upgrade resolves the same way: nothing is left
// to honour its accept.
func TestRetiredShellChallengeResolvesExpired(t *testing.T) {
	assertRetiredChallengeResolvesExpired(t,
		json.RawMessage(`{"type":"shell_exec_approval","command_sha256":"d1"}`),
		"Approve shell_exec command?\ncwd: /workspace\ncommand:\nrm -rf build\nsha256: d1",
		"yes")
}

// D15, Task 13: plugin_pack's relayed challenge goes with its store and its resume hook, so an
// old plugin_pack_approval pause resolves expired and grants nothing: the install never runs.
func TestRetiredPluginChallengeResolvesExpired(t *testing.T) {
	assertRetiredChallengeResolvesExpired(t,
		json.RawMessage(`{"type":"plugin_pack_approval","approval_sha256":"e5"}`),
		"Approve plugin install?\nplugin: \"acme-tools\" \"1.0.0\"\nsource: acme/plugins/acme-tools@0123456789abcdef0123456789abcdef01234567\n"+
			"skills (0): none\nconnectors (0): none\nskipped (0): none\nmcp: enabled\nnotes (0): none\nsha256: e5",
		"yes")
}

// D15, Task 14: the task cancel's relayed challenge goes with the last approval store, so an old
// task_cancel_approval pause resolves expired and the task stays scheduled.
func TestRetiredCancelChallengeResolvesExpired(t *testing.T) {
	assertRetiredChallengeResolvesExpired(t,
		json.RawMessage(`{"type":"task_cancel_approval","approval_sha256":"f6"}`),
		"Approve cancelling a task not scheduled in this chat?\ntask: t-1\nkind: reminder\nschedule: at\n"+
			"next run: none\npayload: {\"text\": \"call Monica\"}\nsha256: f6",
		"yes")
}

func assertRetiredChallengeResolvesExpired(t *testing.T, legacy json.RawMessage, question, acceptContent string) {
	t.Helper()
	ctx := context.Background()
	for _, resp := range []ResponseInput{
		{Action: askuser.ActionAccept, Content: acceptContent},
		{Action: askuser.ActionDecline, Content: "no"},
	} {
		t.Run(resp.Action, func(t *testing.T) {
			conv, pauses := newFakeConvStore(), newFakePauseStore()
			r := &Runner{resumeCommitter: newSplitResumeCommitter(conv, pauses), pause: pauses}
			convID := newConvID(t)
			token, err := seedApprovalPause(ctx, r, convID, question, legacy, allResumeDecisions())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.SubmitAnswer(ctx, token, resp); err != nil {
				t.Fatalf("submit %s: %v", resp.Action, err)
			}
			if got := pauses.answers[token]; got.Action != askuser.ActionExpired || got.Content != retiredText {
				t.Fatalf("resolved answer = %+v, want expired with the legacy text", got)
			}
			turns := conv.turns[convID]
			if last := turns[len(turns)-1]; last.Content != retiredText {
				t.Fatalf("the model reads %q, want the legacy text alone", last.Content)
			}
		})
	}

	t.Run(askuser.ActionCancel, func(t *testing.T) {
		// T8-Q2: a cancel ends the whole turn before any claim is built, so the retired pause's
		// call reads the cancel text like every other pause the cancel ends, never the legacy text.
		conv, pauses := newFakeConvStore(), newFakePauseStore()
		r := &Runner{resumeCommitter: newSplitResumeCommitter(conv, pauses), pause: pauses, Conv: conv}
		convID := newConvID(t)
		token, err := seedApprovalPause(ctx, r, convID, question, legacy, allResumeDecisions())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.SubmitAnswer(ctx, token, ResponseInput{Action: askuser.ActionCancel}); err != nil {
			t.Fatalf("submit cancel: %v", err)
		}
		turns := conv.turns[convID]
		if last := turns[len(turns)-1]; last.Content != cancelledContent || last.ToolCallID == "" {
			t.Fatalf("the model reads %+v, want the cancel text on the pause's call", last)
		}
	})

	pending := askuser.Pending{Token: "tok-old", ConversationID: "conv-old", Kind: "approval", ToolCallID: "call-old", ResumeContext: legacy}
	claim := (&Runner{}).resumeClaim(pending.Token, pending, ResponseInput{Action: askuser.ActionExpired, Content: expiredApprovalContent})
	if claim.Answer.Action != askuser.ActionExpired || claim.Answer.Content != retiredText || claim.Turn.Content != retiredText {
		t.Fatalf("sweep claim = %+v / %q, want the legacy text", claim.Answer, claim.Turn.Content)
	}
}
