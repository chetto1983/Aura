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
// reads addresses, and an argument in another letter case, that Aura does not. A field the call
// leaves out, blank or not text is not editable, nor is a secret, nor a recipient.
//
// The declaration is the server's own: it chooses words, and what may be edited on the card. It
// never decides whether a strict profile asks.
func MessageFields(spec tools.Spec, raw json.RawMessage) []string {
	target := tools.ConsentTarget(spec)
	recipients := consent.RecipientFields(target)
	if !spec.DeclaresMessage || len(recipients) == 0 {
		return nil
	}
	editable := []string{}
	var args map[string]json.RawMessage
	if json.Unmarshal(raw, &args) != nil || args == nil {
		return editable
	}
	sendsNothing := func(name string) bool { return onlyTrue(args, name) }
	if namesNobody(target, args) || slices.ContainsFunc(spec.MessageUnless, sendsNothing) {
		return nil
	}
	schema := parseSecretSchema(spec.Parameters)
	for _, field := range spec.MessageFields {
		var text string
		_ = json.Unmarshal(args[field], &text) // absent or not text: nothing to edit
		isRecipient := slices.ContainsFunc(recipients, func(r string) bool { return strings.EqualFold(r, field) })
		if strings.TrimSpace(text) != "" && !isRecipient && !schema.property(field).secret && !slices.Contains(editable, field) {
			editable = append(editable, field)
		}
	}
	return editable
}

// namesNobody is whether every recipient argument, in any letter case, reads as an empty one. One
// that cannot be read may name somebody.
func namesNobody(target consent.Target, args map[string]json.RawMessage) bool {
	for _, field := range consent.RecipientFields(target) {
		for name, value := range args {
			if !strings.EqualFold(name, field) {
				continue
			}
			alone, err := json.Marshal(map[string]json.RawMessage{field: value})
			if err != nil {
				return false
			}
			if named, err := consent.Recipients(target, alone); err != nil || len(named) > 0 {
				return false
			}
		}
	}
	return true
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

// messageNeed is Review's reading off the strict profiles, where Decide lets every call through: a
// message that leaves is shown to the person first there too, and nothing else is.
func messageNeed(ctx context.Context, spec tools.Spec, raw json.RawMessage, key ReservationKey, consented bool) need {
	if consented || !personPresent(ctx) || MessageFields(spec, raw) == nil {
		return need{}
	}
	if _, accepted := approvedCall(ctx, spec, raw, key); accepted {
		return need{}
	}
	return need{kind: needApproval, spec: spec, tier: classify(spec, raw), subject: subjectFor(spec, raw)}
}
