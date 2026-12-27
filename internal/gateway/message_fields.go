package gateway

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/consent"
)

// MessageFields names the arguments of this call the operator may correct before it is sent, in the
// order its server declares them: nil when the call is not a message, empty when it is one with
// nothing to edit. A call that names nobody, or whose server says it sends nothing (a true
// MessageUnless argument), is not a message. Where that cannot be told, it is one: a mail server
// reads addresses, and an argument in another letter case, that Aura does not. So is every call of a
// tool that declares no recipient argument, and then nothing of it is editable. A field the call
// leaves out, blank or not text is not editable, nor is a secret, nor a recipient, nor one the card
// cannot tell from another argument (oneOnTheCard).
//
// The declaration is the server's own: it chooses words, and what may be edited on the card. It
// never decides whether a strict profile asks.
func MessageFields(spec tools.Spec, raw json.RawMessage) []string {
	target := tools.ConsentTarget(spec)
	recipients := target.RecipientFields
	if !spec.DeclaresMessage {
		return nil
	}
	editable := []string{}
	var args map[string]json.RawMessage
	if json.Unmarshal(raw, &args) != nil || args == nil {
		return editable
	}
	sendsNothing := func(name string) bool { return onlyTrue(args, name) }
	if slices.ContainsFunc(spec.MessageUnless, sendsNothing) {
		return nil
	}
	if len(recipients) == 0 {
		return editable
	}
	if namesNobody(target, args) {
		return nil
	}
	schema := parseSecretSchema(spec.Parameters)
	for _, field := range spec.MessageFields {
		var text string
		_ = json.Unmarshal(args[field], &text) // absent or not text: nothing to edit
		isRecipient := slices.ContainsFunc(recipients, func(r string) bool { return strings.EqualFold(r, field) })
		if strings.TrimSpace(text) != "" && !isRecipient && !schema.property(field).secret &&
			oneOnTheCard(args, field) && !slices.Contains(editable, field) {
			editable = append(editable, field)
		}
	}
	return editable
}

// oneOnTheCard is whether the card shows the argument under its own name and no other argument under
// that name in any letter case. An edit would otherwise change one spelling while the server reads
// the other ("body" beside "Body"), or be shown on the other's line ("body" beside one with an
// invisible character).
func oneOnTheCard(args map[string]json.RawMessage, field string) bool {
	if cardName(field) != field {
		return false
	}
	for name := range args {
		if name != field && strings.EqualFold(cardName(name), field) {
			return false
		}
	}
	return true
}

// namesNobody is whether every recipient argument, in any letter case, reads as an empty one. One
// that cannot be read may name somebody.
func namesNobody(target consent.Target, args map[string]json.RawMessage) bool {
	named, err := namedRecipients(target, args)
	return err == nil && len(named) == 0
}

// namedRecipients is consent.Recipients over the recipient arguments in any letter case, every
// spelling counted: which one the server reads is not known.
func namedRecipients(target consent.Target, args map[string]json.RawMessage) ([]string, error) {
	var named []string
	for _, field := range target.RecipientFields {
		for name, value := range args {
			if !strings.EqualFold(name, field) {
				continue
			}
			alone, err := json.Marshal(map[string]json.RawMessage{field: value})
			if err != nil {
				return nil, err
			}
			read, err := consent.Recipients(target, alone)
			if err != nil {
				return nil, err
			}
			named = append(named, read...)
		}
	}
	slices.Sort(named)
	return slices.Compact(named), nil
}

// onlyTrue is whether the argument is there, in any letter case, and true in every spelling: with
// two that disagree, which one the server reads is not known.
func onlyTrue(args map[string]json.RawMessage, name string) bool {
	found := false
	for key, value := range args {
		if !strings.EqualFold(key, name) {
			continue
		}
		if string(value) != "true" {
			return false
		}
		found = true
	}
	return found
}

// messageNeed is what Review and Standing read off the strict profiles, where Decide lets every call
// through: a message that leaves is shown to the person first there too, and nothing else is.
func messageNeed(ctx context.Context, spec tools.Spec, raw json.RawMessage, key ReservationKey, consented bool) need {
	if consented || !personPresent(ctx) || MessageFields(spec, raw) == nil {
		return need{}
	}
	if _, accepted := approvedCall(ctx, spec, raw, key); accepted {
		return need{}
	}
	return need{kind: needApproval, spec: spec, tier: classify(spec, raw), subject: subjectFor(spec, raw)}
}
