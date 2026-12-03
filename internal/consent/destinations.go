package consent

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// outboundFields are the argument fields that name a send's recipients, read against the mounted
// schemas on 2026-12-01: the PIM's SendEmailTool (aura-pim-mcp 68f8935) and the WhatsApp send
// tools' `recipient` in the deployed manifest
// (internal/agent/tools/testdata/deferred_manifest.json). Every one is Destructive at the bridge
// (mcptools bridge_risk.go), so a run's consent binds it.
var outboundFields = map[Target][]string{
	{"recipe:calendar", "send_email"}:         {"to", "cc"},
	{"recipe:whatsapp", "send_message"}:       {"recipient"},
	{"recipe:whatsapp", "send_file"}:          {"recipient"},
	{"recipe:whatsapp", "send_audio_message"}: {"recipient"},
	{"recipe:whatsapp", "send_reaction"}:      {"recipient"},
}

// IsOutbound reports whether a tool sends to the people its arguments name, so its consent binds
// recipients. A raw MCP tool (no recipe) never matches: every row is a managed recipe's.
func IsOutbound(t Target) bool {
	_, ok := outboundFields[t]
	return ok
}

// Recipients reads the canonical recipients a call of an outbound tool names, sorted and unique;
// nil for any other tool. Arguments that are not an object of strings or string lists are an
// error, never an empty set.
func Recipients(t Target, raw json.RawMessage) ([]string, error) {
	fields, ok := outboundFields[t]
	if !ok {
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
			if c := CanonicalRecipient(v); c != "" {
				out = append(out, c)
			}
		}
	}
	return sortedSet(out), nil
}

var errNoRecipient = errors.New("recipients: the call names no recipient")

// RecipientsOutside returns the canonical recipients a call of an outbound tool names that s does
// not bind, sorted; nil when s binds them all, and for any other tool. s may store any spelling.
// A call whose recipients cannot be read, or a send that names nobody, is an error: a check that
// cannot read the call never lets it through.
func RecipientsOutside(t Target, s Subject, raw json.RawMessage) ([]string, error) {
	if !IsOutbound(t) {
		return nil, nil
	}
	called, err := Recipients(t, raw)
	if err != nil {
		return nil, err
	}
	if len(called) == 0 {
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
