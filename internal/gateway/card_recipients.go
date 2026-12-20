package gateway

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/consent"
)

// recipientsLineRunes is the bound of aura.tool_approvals.recipients (migration 0186), in
// characters: one line of the Activity panel.
const recipientsLineRunes = 120

// CardRecipients names whom a parked call sends to, for the history of the card: the canonical
// recipients its declared recipient fields name (consent.Recipients), joined with ", ". A field
// whose card value shows the mask anywhere shows as the mask, never its value. Arguments the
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
		if value, present := args[field]; present && masksOnTheCard(value, schema.property(field)) {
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
	return fitRecipients(recipients, hidden)
}

// masksOnTheCard is whether the card shows any part of the value as the mask: the field itself,
// an array's items, or a member, as the card's own rendering decides.
func masksOnTheCard(value json.RawMessage, s secretSchema) bool {
	shown, err := cardValue(bytes.TrimSpace(value), s)
	return err != nil || strings.Contains(shown, hiddenValue)
}

// fitRecipients joins whole recipients within the record's line, counting the ones left out as
// "+N": an address is never cut in half. The mask, when a field was hidden, always shows.
func fitRecipients(recipients []string, hidden bool) string {
	var tail []string
	if hidden {
		tail = []string{hiddenValue}
	}
	for kept := len(recipients); ; kept-- {
		line := strings.Join(append(recipients[:kept:kept], tail...), ", ")
		if left := len(recipients) - kept; left > 0 {
			line = strings.TrimPrefix(line+" +"+strconv.Itoa(left), " ")
		}
		if kept == 0 || utf8.RuneCountInString(line) <= recipientsLineRunes {
			return line
		}
	}
}

// namesSomeone is whether a recipient field's value is more than an empty one.
func namesSomeone(value json.RawMessage) bool {
	switch string(bytes.TrimSpace(value)) {
	case "", "null", `""`, "[]":
		return false
	}
	return true
}
