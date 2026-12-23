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
// MessageUnless argument), is not a message. A field the call leaves out, blank or not text is not
// editable, nor is a secret, nor a recipient: a server reads "To" and "to" as one field, so a
// recipient is one in any letter case.
//
// The declaration is the server's own: it chooses words, and what may be edited on the card. It
// never decides whether a strict profile asks.
func MessageFields(spec tools.Spec, raw json.RawMessage) []string {
	if !spec.DeclaresMessage || CardRecipients(spec, raw) == "" {
		return nil
	}
	var args map[string]any
	if json.Unmarshal(raw, &args) != nil {
		return nil
	}
	if slices.ContainsFunc(spec.MessageUnless, func(name string) bool { return args[name] == true }) {
		return nil
	}
	recipients := consent.RecipientFields(tools.ConsentTarget(spec))
	schema := parseSecretSchema(spec.Parameters)
	editable := []string{}
	for _, field := range spec.MessageFields {
		text, _ := args[field].(string)
		isRecipient := slices.ContainsFunc(recipients, func(r string) bool { return strings.EqualFold(r, field) })
		if strings.TrimSpace(text) != "" && !isRecipient && !schema.property(field).secret && !slices.Contains(editable, field) {
			editable = append(editable, field)
		}
	}
	return editable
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
