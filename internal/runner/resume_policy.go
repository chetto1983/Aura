package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/messagedrafts"
)

const allowedDecisionsField = "allowed_decisions"

// ErrResumeDecisionNotAllowed reports a decision outside the pause's persisted policy.
var ErrResumeDecisionNotAllowed = errors.New("resume decision not allowed")

func allResumeDecisions() []string {
	return []string{askuser.ActionAccept, askuser.ActionDecline, askuser.ActionCancel}
}

// ResumeContextWithDecisionPolicy records the server-authored per-pause policy in the
// existing resume_context object. The canonical action order makes persisted JSON stable,
// while preserving every caller-owned context field its readers use.
func ResumeContextWithDecisionPolicy(raw json.RawMessage, allowed []string) (json.RawMessage, error) {
	normalized, err := normalizeAllowedDecisions(allowed)
	if err != nil {
		return nil, err
	}
	fields := make(map[string]json.RawMessage)
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
			return nil, fmt.Errorf("approval resume_context must be a JSON object")
		}
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("marshal approval decision policy: %w", err)
	}
	fields[allowedDecisionsField] = encoded
	out, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("marshal approval resume_context: %w", err)
	}
	return out, nil
}

func normalizeAllowedDecisions(allowed []string) ([]string, error) {
	selected := make(map[string]bool, len(allowed))
	for _, action := range allowed {
		if !knownResumeAction(action) {
			return nil, fmt.Errorf("invalid approval decision %q", action)
		}
		selected[action] = true
	}
	normalized := make([]string, 0, len(selected))
	for _, action := range allResumeDecisions() {
		if selected[action] {
			normalized = append(normalized, action)
		}
	}
	return normalized, nil
}

// validatePendingResumeDecision checks one answer against the pause it resumes, on every resume
// path (the resolve route, /agent/run resume[], Telegram, the REPL): the action against the
// persisted policy, and the accept of a parked tool call against its card's stored options
// (T12-C4), so a sentence, a "no" or an empty reply never runs the call. Edits come only with the
// accept of a parked call; its record then says whether it takes them (applyEditsTx).
func validatePendingResumeDecision(pending askuser.Pending, resp ResponseInput) error {
	action := resp.Action
	if messagedrafts.IsReviewPause(pending.ResumeContext) {
		return fmt.Errorf("%w: message draft requires its dedicated review route", ErrResumeDecisionNotAllowed)
	}
	if !knownResumeAction(action) {
		return fmt.Errorf("%w: action %q must be accept|decline|cancel", askuser.ErrInvalidAnswer, action)
	}
	allowed, err := persistedAllowedDecisions(pending.ResumeContext)
	if err != nil {
		return fmt.Errorf("%w: invalid persisted policy", ErrResumeDecisionNotAllowed)
	}
	if !slices.Contains(allowed, action) {
		return fmt.Errorf("%w: action %q", ErrResumeDecisionNotAllowed, action)
	}
	if len(resp.Edits) > 0 && (action != askuser.ActionAccept || !approvaltext.IsToolApproval(pending.ResumeContext)) {
		return notEditable(resp.Edits)
	}
	if action == askuser.ActionAccept && approvaltext.IsToolApproval(pending.ResumeContext) &&
		!namesStoredOption(pending.Options, resp.Content) {
		return fmt.Errorf("%w: accept one of the card's options", askuser.ErrInvalidAnswer)
	}
	return nil
}

// namesStoredOption reports whether answer is the value of one of the options a card stored.
func namesStoredOption(options json.RawMessage, answer string) bool {
	var stored []gateway.ScopeOption
	if answer == "" || json.Unmarshal(options, &stored) != nil {
		return false
	}
	return slices.ContainsFunc(stored, func(o gateway.ScopeOption) bool { return o.Value == answer })
}

func persistedAllowedDecisions(raw json.RawMessage) ([]string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("allowed_decisions is required")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil {
		return nil, errors.New("resume_context must be an object")
	}
	encoded, present := fields[allowedDecisionsField]
	if !present {
		return nil, errors.New("allowed_decisions is required")
	}
	var allowed []string
	if err := json.Unmarshal(encoded, &allowed); err != nil || allowed == nil {
		return nil, errors.New("allowed_decisions must be an array")
	}
	normalized, err := normalizeAllowedDecisions(allowed)
	if err != nil {
		return nil, err
	}
	return normalized, nil
}

func knownResumeAction(action string) bool {
	switch action {
	case askuser.ActionAccept, askuser.ActionDecline, askuser.ActionCancel:
		return true
	default:
		return false
	}
}
