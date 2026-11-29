package runner

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

func TestValidatePendingResumeDecision(t *testing.T) {
	tests := []struct {
		name   string
		ctx    string
		action string
		want   error
	}{
		{name: "missing policy fails closed", ctx: `{"type":"approval"}`, action: askuser.ActionAccept, want: ErrResumeDecisionNotAllowed},
		{name: "non-object context fails closed", ctx: `"invalid"`, action: askuser.ActionDecline, want: ErrResumeDecisionNotAllowed},
		{name: "restricted policy permits decline", ctx: `{"allowed_decisions":["decline"]}`, action: askuser.ActionDecline},
		{name: "restricted policy rejects accept", ctx: `{"allowed_decisions":["decline"]}`, action: askuser.ActionAccept, want: ErrResumeDecisionNotAllowed},
		{name: "empty policy rejects cancel", ctx: `{"allowed_decisions":[]}`, action: askuser.ActionCancel, want: ErrResumeDecisionNotAllowed},
		{name: "null policy fails closed", ctx: `{"allowed_decisions":null}`, action: askuser.ActionDecline, want: ErrResumeDecisionNotAllowed},
		{name: "unknown persisted decision fails closed", ctx: `{"allowed_decisions":["approve"]}`, action: askuser.ActionAccept, want: ErrResumeDecisionNotAllowed},
		{name: "unknown submitted action is invalid", ctx: `{}`, action: "approve", want: askuser.ErrInvalidAnswer},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validatePendingResumeDecision(askuser.Pending{ResumeContext: json.RawMessage(tc.ctx)}, ResponseInput{Action: tc.action})
			if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
				t.Fatalf("validatePendingResumeDecision() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestValidatePendingResumeDecisionReportsInvalidPersistedPolicy(t *testing.T) {
	err := validatePendingResumeDecision(
		askuser.Pending{ResumeContext: json.RawMessage(`{"type":"approval"}`)},
		ResponseInput{Action: askuser.ActionDecline},
	)
	const want = "resume decision not allowed: invalid persisted policy"
	if err == nil || err.Error() != want {
		t.Fatalf("validatePendingResumeDecision() error = %v, want %q", err, want)
	}
}

func TestResumeContextWithDecisionPolicy(t *testing.T) {
	raw, err := ResumeContextWithDecisionPolicy(
		json.RawMessage(`{"type":"scheduled","nonce":"keep"}`),
		[]string{askuser.ActionCancel, askuser.ActionDecline, askuser.ActionDecline},
	)
	if err != nil {
		t.Fatalf("ResumeContextWithDecisionPolicy: %v", err)
	}
	var got struct {
		Type             string   `json:"type"`
		Nonce            string   `json:"nonce"`
		AllowedDecisions []string `json:"allowed_decisions"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode policy context: %v", err)
	}
	if got.Type != "scheduled" || got.Nonce != "keep" {
		t.Fatalf("context fields not preserved: %s", raw)
	}
	if want := []string{askuser.ActionDecline, askuser.ActionCancel}; !slices.Equal(got.AllowedDecisions, want) {
		t.Fatalf("allowed_decisions = %v, want %v", got.AllowedDecisions, want)
	}
}

func TestResumeContextWithDecisionPolicyRejectsInvalidInput(t *testing.T) {
	if _, err := ResumeContextWithDecisionPolicy(json.RawMessage(`[]`), allResumeDecisions()); err == nil {
		t.Fatal("non-object resume_context must be rejected at mint")
	}
	if _, err := ResumeContextWithDecisionPolicy(nil, []string{"approve"}); err == nil {
		t.Fatal("unknown decision must be rejected at mint")
	}
}

func TestPersistedAllowedDecisions(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    []string
		wantErr string
	}{
		{name: "empty", wantErr: "allowed_decisions is required"},
		{name: "null context", raw: `null`, wantErr: "allowed_decisions is required"},
		{name: "non-object", raw: `"invalid"`, wantErr: "resume_context must be an object"},
		{name: "missing field", raw: `{}`, wantErr: "allowed_decisions is required"},
		{name: "null field", raw: `{"allowed_decisions":null}`, wantErr: "allowed_decisions must be an array"},
		{name: "wrong field type", raw: `{"allowed_decisions":"decline"}`, wantErr: "allowed_decisions must be an array"},
		{name: "unknown decision", raw: `{"allowed_decisions":["approve"]}`, wantErr: `invalid approval decision "approve"`},
		{
			name: "canonicalizes and deduplicates",
			raw:  `{"allowed_decisions":["cancel","decline","cancel"]}`,
			want: []string{askuser.ActionDecline, askuser.ActionCancel},
		},
		{name: "explicit empty policy", raw: `{"allowed_decisions":[]}`, want: []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := persistedAllowedDecisions(json.RawMessage(tc.raw))
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("persistedAllowedDecisions() error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("persistedAllowedDecisions() error = %v", err)
			}
			if got == nil || !slices.Equal(got, tc.want) {
				t.Fatalf("persistedAllowedDecisions() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestKnownResumeAction(t *testing.T) {
	for _, action := range allResumeDecisions() {
		if !knownResumeAction(action) {
			t.Errorf("knownResumeAction(%q) = false", action)
		}
	}
	for _, action := range []string{"", "approve", askuser.ActionExpired, "ACCEPT", " decline "} {
		if knownResumeAction(action) {
			t.Errorf("knownResumeAction(%q) = true", action)
		}
	}
}

// Ruling T12-C4: an accept of a parked call names one of the options its card stored, on every
// resume path. A sentence, an empty reply or another card's option never accepts it; a decline
// needs no option, and an ask_user approval keeps its free reply.
func TestAnAcceptOfAParkedCallNamesAStoredOption(t *testing.T) {
	resumeContext, err := approvaltext.ToolApprovalContext("shell_exec", approvaltext.Presentation{
		Key: approvaltext.ShellKey, Params: map[string]string{"cwd": "/workspace", "command": "rm -rf build", "digest": "ab12"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resumeContext, err = ResumeContextWithDecisionPolicy(resumeContext, allResumeDecisions()); err != nil {
		t.Fatal(err)
	}
	card := askuser.Pending{ResumeContext: resumeContext, Options: json.RawMessage(`[{"label":"Approve once","value":"gateway_scope:once:shell_exec"}]`)}
	for _, tc := range []struct {
		name   string
		card   askuser.Pending
		action string
		answer string
		want   error
	}{
		{name: "an empty accept", card: card, action: askuser.ActionAccept, want: askuser.ErrInvalidAnswer},
		{name: "free text", card: card, action: askuser.ActionAccept, answer: "yes", want: askuser.ErrInvalidAnswer},
		{name: "a refusal in words", card: card, action: askuser.ActionAccept, answer: "no", want: askuser.ErrInvalidAnswer},
		{name: "a JSON refusal", card: card, action: askuser.ActionAccept, answer: `{"approved":false}`, want: askuser.ErrInvalidAnswer},
		{name: "another card's option", card: card, action: askuser.ActionAccept, answer: "gateway_scope:once:skill_manage delete", want: askuser.ErrInvalidAnswer},
		{name: "a card with unreadable options", card: askuser.Pending{ResumeContext: resumeContext, Options: json.RawMessage(`{}`)}, action: askuser.ActionAccept, answer: "gateway_scope:once:shell_exec", want: askuser.ErrInvalidAnswer},
		{name: "the stored option", card: card, action: askuser.ActionAccept, answer: "gateway_scope:once:shell_exec"},
		{name: "a decline", card: card, action: askuser.ActionDecline},
		{name: "an ask_user approval", card: askuser.Pending{ResumeContext: json.RawMessage(`{"allowed_decisions":["accept","decline","cancel"]}`)}, action: askuser.ActionAccept, answer: "sì"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validatePendingResumeDecision(tc.card, ResponseInput{Action: tc.action, Content: tc.answer})
			if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

// The check sits in the Runner, so a resume that reaches no HTTP route is refused too, single or
// batched, and the record stays pending.
func TestEveryResumePathRefusesAnAcceptOutsideTheStoredOptions(t *testing.T) {
	h, c := newApprovalHarness(t)
	token := c.tokenOf(t, "G")
	if _, err := h.r.SubmitAnswer(ownedCtx(), token, ResponseInput{Action: askuser.ActionAccept, Content: "no"}); !errors.Is(err, askuser.ErrInvalidAnswer) {
		t.Fatalf("SubmitAnswer = %v, want ErrInvalidAnswer", err)
	}
	if _, err := h.r.SubmitAnswers(ownedCtx(), map[string]ResponseInput{token: {Action: askuser.ActionAccept, Content: "yes"}}); !errors.Is(err, askuser.ErrInvalidAnswer) {
		t.Fatalf("SubmitAnswers = %v, want ErrInvalidAnswer", err)
	}
	if s := c.statusOf(token); s != toolapprovals.StatusPending || len(c.claims) != 0 {
		t.Fatalf("record = %s, claims = %d; want the card still pending", s, len(c.claims))
	}
}
