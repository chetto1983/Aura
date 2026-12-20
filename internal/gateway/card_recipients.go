package gateway

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/consent"
)

// CardRecipients names whom a parked call sends to, for the history of the card: the canonical
// recipients its declared recipient fields name (consent.Recipients), joined with ", ". A field
// the tool's schema marks writeOnly shows as the card's mask, never its value. Arguments the
// consent cannot read name nobody: "" is a missing line on a record, never a refused card.
func CardRecipients(spec tools.Spec, raw json.RawMessage) string {
	target := tools.ConsentTarget(spec)
	fields := consent.RecipientFields(target)
	if len(fields) == 0 {
		return ""
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(raw, &args); err != nil || args == nil {
		return ""
	}
	schema := parseSecretSchema(spec.Parameters)
	hidden := false
	for _, field := range fields {
		if value, present := args[field]; present && schema.property(field).secret {
			hidden = hidden || namesSomeone(value)
			delete(args, field)
		}
	}
	shown, err := json.Marshal(args)
	if err != nil {
		return ""
	}
	recipients, err := consent.Recipients(target, shown)
	if err != nil {
		return ""
	}
	if hidden {
		recipients = append(recipients, hiddenValue)
	}
	return strings.Join(recipients, ", ")
}

// namesSomeone is whether a recipient field's value is more than an empty one.
func namesSomeone(value json.RawMessage) bool {
	switch string(bytes.TrimSpace(value)) {
	case "", "null", `""`, "[]":
		return false
	}
	return true
}
