package consent

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// CardRecipient reads one recipient a card names the way RecipientsOutside matches it: through the
// parser a call's own recipients go through, and it must name exactly one.
func CardRecipient(v string) (string, error) {
	got, err := canonicalRecipients(v)
	if err != nil {
		return "", err
	}
	if len(got) != 1 {
		return "", errors.New("a card entry names exactly one recipient")
	}
	return got[0], nil
}

// IsOutbound reports whether a tool sends to the people its arguments name, so its consent binds
// recipients.
func IsOutbound(t Target) bool {
	return len(t.RecipientFields) > 0
}

// Recipients reads the canonical recipients a call of an outbound tool names, sorted and unique;
// nil for any other tool. Each element is read by canonicalRecipients. Arguments that are not an object
// of strings or string lists, or an element that cannot be read, are an error, never an empty set.
func Recipients(t Target, raw json.RawMessage) ([]string, error) {
	if !IsOutbound(t) {
		return nil, nil
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(raw, &args); err != nil || args == nil {
		return nil, errors.New("recipients: the arguments are not a JSON object")
	}
	var out []string
	for _, field := range t.RecipientFields {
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

var (
	errNoRecipient          = errors.New("recipients: the call names no recipient")
	errRecipientsUndeclared = errors.New("the tool no longer names its recipients, so the ones this task approved cannot be checked")
)

// RecipientsOutside returns the canonical recipients a call of an outbound tool names that s does
// not bind, sorted; nil when s binds them all, and for any other tool whose s binds nobody. s may
// store any spelling CardRecipient reads; an entry it cannot read binds nobody.
// A subject that binds recipients on a tool that is no longer outbound (its declaration lost) is an
// error: the card's recipients would otherwise stop binding without a sound (final review m1).
// A call whose recipients cannot be read is an error: a check that cannot read the call never lets
// it through. So is a call that names nobody of a tool whose schema requires a recipient. Of any other
// tool such a call reaches nobody: its server refuses one that would email someone it does not name
// (docs/superpowers/specs/2026-12-03-gofer-send-recipients-design.md, calendar tools).
func RecipientsOutside(t Target, s Subject, raw json.RawMessage) ([]string, error) {
	if !IsOutbound(t) {
		if len(s.Recipients) > 0 {
			return nil, errRecipientsUndeclared
		}
		return nil, nil
	}
	called, err := Recipients(t, raw)
	if err != nil {
		return nil, err
	}
	if len(called) == 0 {
		if t.RecipientRequired {
			return nil, errNoRecipient
		}
		return nil, nil
	}
	var outside []string
	for _, r := range called {
		if !slices.ContainsFunc(s.Recipients, func(bound string) bool {
			c, err := CardRecipient(bound)
			return err == nil && c == r
		}) {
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
