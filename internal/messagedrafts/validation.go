// Package messagedrafts validates the exact arguments an operator reviews before
// a trusted WhatsApp send. No model-supplied field can widen the target.
package messagedrafts

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/storedjson"
)

const maxDraftArgsBytes = 256 * 1024
const maxDraftJSONDepth = 32

var errInvalidDraftArgs = errors.New("message draft arguments are invalid")

// ErrInvalidArgs is returned when editable fields do not match the trusted
// message schema. Callers may map it to a client error without exposing content.
var ErrInvalidArgs = errInvalidDraftArgs

// Target is host-owned provenance, copied from the trusted managed recipe after
// the bridge has selected the exact server tool. The client never supplies it.
// Action is empty on every target a send accepts. aura.message_drafts keeps the email
// drafts of the retired PIM as history, some with the multiplexed calendar tool's
// "send_email" action (migration 0158); no send, edit or review accepts them.
type Target struct {
	Recipe string
	Tool   string
	Action string
}

var whatsAppTarget = Target{Recipe: "recipe:whatsapp", Tool: "send_message"}

// TrustedOutboundTarget matches only the managed bridge's host-owned recipe and
// raw MCP tool identity. The registered name may be truncated with a hash.
func TrustedOutboundTarget(spec tools.Spec) (Target, bool) {
	if spec.TrustedRecipeSource == whatsAppTarget.Recipe && spec.TrustedRecipeTool == whatsAppTarget.Tool {
		return whatsAppTarget, true
	}
	return Target{}, false
}

// MaySend is whether the tool is the outbound one, or another of its managed server that may act on
// somebody else.
func MaySend(spec tools.Spec) bool {
	return spec.TrustedRecipeSource == whatsAppTarget.Recipe && (spec.Destructive || spec.TrustedRecipeTool == whatsAppTarget.Tool)
}

// MergeApprovedArgs applies only schema-supported editable fields, then checks
// the whole effective call. The returned JSON is the sole argument body that may
// be fingerprinted and dispatched after a durable one-shot claim.
func MergeApprovedArgs(target Target, original, overrides json.RawMessage) (json.RawMessage, error) {
	base, err := strictObject(original)
	if err != nil {
		return nil, err
	}
	if len(overrides) == 0 {
		overrides = json.RawMessage(`{}`)
	}
	edits, err := strictObject(overrides)
	if err != nil {
		return nil, err
	}
	if target != whatsAppTarget {
		return nil, errInvalidDraftArgs
	}
	allowedOriginal := fieldSet("recipient", "message", "quoted_message_id", "quoted_sender_jid", "quoted_content")
	editable := fieldSet(editableFields(target)...)
	if err := rejectUnknownFields(base, allowedOriginal); err != nil {
		return nil, err
	}
	for key, value := range edits {
		if !editable[key] {
			return nil, errInvalidDraftArgs
		}
		base[key] = value
	}
	if err := validateWhatsApp(base); err != nil {
		return nil, err
	}
	out, err := json.Marshal(base)
	if err != nil || len(out) > maxDraftArgsBytes {
		return nil, errInvalidDraftArgs
	}
	return out, nil
}

// rejectUnknownFields names every key the send does not accept, and the ones it does: the error
// reaches the model that made the call, which can only fix the fields it is told about.
func rejectUnknownFields(base map[string]json.RawMessage, allowed map[string]bool) error {
	var unknown []string
	for key := range base {
		if !allowed[key] {
			unknown = append(unknown, fmt.Sprintf("%q", key))
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	slices.Sort(unknown)
	accepted := make([]string, 0, len(allowed))
	for key := range allowed {
		accepted = append(accepted, key)
	}
	slices.Sort(accepted)
	return fmt.Errorf("%w: fields %s are not accepted; send only %s",
		errInvalidDraftArgs, strings.Join(unknown, ", "), strings.Join(accepted, ", "))
}

// fieldError names the field to change and never its value, since the reason reaches the model.
func fieldError(key, problem string) error {
	return fmt.Errorf("%w: field %q %s", errInvalidDraftArgs, key, problem)
}

func fieldSet(names ...string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, name := range names {
		out[name] = true
	}
	return out
}

// strictObject rejects keys that read as one at every depth, including fixed
// quote metadata, so the review UI and the sidecar cannot disagree
// over a last-key-wins interpretation; it also rejects trailing JSON values and
// text or numbers the draft's jsonb column cannot store (storedjson.Check). The
// refusal says what to change; it names keys, never values.
func strictObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || len(raw) > maxDraftArgsBytes {
		return nil, errInvalidDraftArgs
	}
	if problem, fix := storedjson.Explain(storedjson.Check(raw, maxDraftJSONDepth)); problem != "" {
		return nil, fmt.Errorf("%w: the arguments hold %s; %s", errInvalidDraftArgs, problem, fix)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, errInvalidDraftArgs
	}
	return object, nil
}

func validateWhatsApp(base map[string]json.RawMessage) error {
	recipient, err := requiredString(base, "recipient", 256)
	if err != nil {
		return err
	}
	if strings.ContainsAny(recipient, " \t\r\n") {
		return fieldError("recipient", "must have no spaces or line breaks, such as 393331234567")
	}
	if _, err := requiredString(base, "message", 64*1024); err != nil {
		return err
	}
	for _, key := range []string{"quoted_message_id", "quoted_sender_jid", "quoted_content"} {
		if err := optionalString(base, key, 64*1024); err != nil {
			return err
		}
	}
	return nil
}

func requiredString(base map[string]json.RawMessage, key string, limit int) (string, error) {
	raw, ok := base[key]
	if !ok {
		return "", fieldError(key, "is required")
	}
	var value string
	if json.Unmarshal(raw, &value) != nil || strings.TrimSpace(value) == "" || len(value) > limit {
		return "", fieldError(key, fmt.Sprintf("must be a non-empty string of at most %d bytes", limit))
	}
	return value, nil
}

func optionalString(base map[string]json.RawMessage, key string, limit int) error {
	raw, ok := base[key]
	if !ok {
		return nil
	}
	var value string
	if json.Unmarshal(raw, &value) != nil || len(value) > limit {
		return fieldError(key, fmt.Sprintf("must be a string of at most %d bytes", limit))
	}
	return nil
}
