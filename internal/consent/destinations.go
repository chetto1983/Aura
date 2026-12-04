package consent

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// toolKey names a table row; Target cannot, since it holds a slice.
type toolKey struct{ recipe, tool string }

// outboundFields are the argument fields that name a send's recipients, for the servers that do not
// declare them, read against the mounted schemas on 2026-12-01: the PIM's SendEmailTool
// (aura-pim-mcp 68f8935) and the WhatsApp send tools' `recipient` in the deployed manifest
// (internal/agent/tools/testdata/deferred_manifest.json). Every one is Destructive at the bridge
// (mcptools bridge_risk.go), so a run's consent binds it.
var outboundFields = map[toolKey][]string{
	{"recipe:calendar", "send_email"}:         {"to", "cc"},
	{"recipe:whatsapp", "send_message"}:       {"recipient"},
	{"recipe:whatsapp", "send_file"}:          {"recipient"},
	{"recipe:whatsapp", "send_audio_message"}: {"recipient"},
	{"recipe:whatsapp", "send_reaction"}:      {"recipient"},
}

// fieldsFor are the argument fields that name a call's recipients: the ones the tool declares, else
// its row in the table.
func fieldsFor(t Target) []string {
	if len(t.RecipientFields) > 0 {
		return t.RecipientFields
	}
	return outboundFields[toolKey{t.Recipe, t.Tool}]
}

// IsOutbound reports whether a tool sends to the people its arguments name, so its consent binds
// recipients. A raw MCP tool (no recipe) matches only by declaring its fields: every row is a
// managed recipe's.
func IsOutbound(t Target) bool {
	return len(fieldsFor(t)) > 0
}

// Recipients reads the canonical recipients a call of an outbound tool names, sorted and unique;
// nil for any other tool. An element may be an email address list (canonicalRecipients). Arguments
// that are not an object of strings or string lists, or an element that cannot be read, are an
// error, never an empty set.
func Recipients(t Target, raw json.RawMessage) ([]string, error) {
	fields := fieldsFor(t)
	if len(fields) == 0 {
		return nil, nil
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(raw, &args); err != nil || args == nil {
		return nil, errors.New("recipients: the arguments are not a JSON object")
	}
	var out []string
	for _, field := range fields {
		values, err := stringOrList(args[field])
		if err != nil {
			return nil, fmt.Errorf("recipients: %s %w", field, err)
		}
		for _, v := range values {
			addresses, err := canonicalRecipients(v)
			if err != nil {
				return nil, fmt.Errorf("recipients: %s: %w", field, err)
			}
			out = append(out, addresses...)
		}
	}
	return sortedSet(out), nil
}

var errNoRecipient = errors.New("recipients: the call names no recipient")

// RecipientsOutside returns the canonical recipients a call of an outbound tool names that s does
// not bind, sorted; nil when s binds them all, and for any other tool. s may store any spelling.
// A call whose recipients cannot be read is an error: a check that cannot read the call never lets
// it through. So is a table row's send that names nobody. A declared tool's call that names nobody
// is not: its server refuses any call that would email someone it does not name
// (docs/superpowers/specs/2026-12-03-gofer-send-recipients-design.md, calendar tools).
func RecipientsOutside(t Target, s Subject, raw json.RawMessage) ([]string, error) {
	if !IsOutbound(t) {
		return nil, nil
	}
	called, err := Recipients(t, raw)
	if err != nil {
		return nil, err
	}
	if len(called) == 0 {
		if len(t.RecipientFields) > 0 {
			return nil, nil
		}
		return nil, errNoRecipient
	}
	var outside []string
	for _, r := range called {
		if !slices.ContainsFunc(s.Recipients, func(bound string) bool { return CanonicalRecipient(bound) == r }) {
			outside = append(outside, r)
		}
	}
	return outside, nil
}

func stringOrList(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, errors.New("is neither a string nor a list of strings")
	}
	return many, nil
}
