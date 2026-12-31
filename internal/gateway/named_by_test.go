package gateway

import "testing"

// An id whose server has the call name the same thing in words is not shown (operator, 2026-12-27):
// the name is there to read, and the server refuses the call when it is not that id's. An id the name
// may not stand for stays.
func TestTheCardShowsTheNameInPlaceOfItsID(t *testing.T) {
	t.Parallel()
	pairs := map[string]string{"message_id": "subject"}
	const secret = `{"type":"object","properties":{"subject":{"type":"string","writeOnly":true}}}`
	for name, tt := range map[string]struct {
		namedBy            map[string]string
		schema, args, want string
	}{
		"named":                   {pairs, "", `{"message_id":"4153","subject":"Cancello","body":"b"}`, "subject: Cancello\nbody: b"},
		"in every item of a list": {pairs, "", `{"messages":[{"message_id":"1","subject":"A"},{"message_id":"2","subject":"B"}]}`, "messages: 1. subject: A\n  2. subject: B"},
		"nothing declared":        {nil, "", `{"message_id":"4153","subject":"Cancello"}`, "message_id: 4153\nsubject: Cancello"},
		"no name given":           {pairs, "", `{"message_id":"4153","body":"b"}`, "message_id: 4153\nbody: b"},
		"a name that shows nothing": {
			pairs, "", `{"message_id":"4153","subject":"\u200b "}`, "message_id: 4153\nsubject:  ",
		},
		"a hidden name":               {pairs, secret, `{"message_id":"4153","subject":"Cancello"}`, "message_id: 4153\nsubject: ••••"},
		"a name that is not text":     {pairs, "", `{"message_id":"4153","subject":["Cancello"]}`, "message_id: 4153\nsubject: Cancello"},
		"an id that is not text":      {pairs, "", `{"message_id":["4153"],"subject":"Cancello"}`, "message_id: 4153\nsubject: Cancello"},
		"a second id in other case":   {pairs, "", `{"message_id":"1","Message_ID":"2","subject":"A"}`, "message_id: 1\nMessage_ID: 2\nsubject: A"},
		"a second name in other case": {pairs, "", `{"message_id":"1","subject":"A","SUBJECT":"B"}`, "message_id: 1\nsubject: A\nSUBJECT: B"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spec := mailSpec(tt.schema)
			spec.NamedBy = tt.namedBy
			if got := reviewCard(t, spec, tt.args).Presentation.Params["args"]; got != tt.want {
				t.Fatalf("args = %q, want %q", got, tt.want)
			}
		})
	}
}

// The card says what kind of message leaves, as its server declares it, and only of a message.
func TestTheCardCarriesTheKindOfMessage(t *testing.T) {
	t.Parallel()
	spec := mailSpec("")
	spec.DeclaresMessage, spec.RecipientFields, spec.MessageUnless = true, []string{"to"}, []string{"draft_only"}
	const mail = `{"to":["a@x.test"],"body":"Ciao"}`
	if got, ok := reviewCard(t, spec, mail).Presentation.Params["kind"]; ok {
		t.Errorf("a message of no declared kind has kind %q", got)
	}
	spec.MessageKind = "forward"
	if got := reviewCard(t, spec, mail).Presentation.Params["kind"]; got != "forward" {
		t.Errorf("kind = %q, want forward", got)
	}
	if got, ok := reviewCard(t, spec, `{"to":["a@x.test"],"draft_only":true}`).Presentation.Params["kind"]; ok {
		t.Errorf("a draft, which sends nothing, has kind %q", got)
	}
}
