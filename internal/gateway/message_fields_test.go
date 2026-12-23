package gateway

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/scoring"
)

// sendSpec is a mail server's send, as the bridge leaves it on the spec.
func sendSpec() tools.Spec {
	return tools.Spec{
		Name: "mail__send_message", Mutating: true, Destructive: true,
		RecipientFields: []string{"to", "cc"},
		DeclaresMessage: true, MessageFields: []string{"subject", "body", "html_body"}, MessageUnless: []string{"draft_only"},
		Parameters: json.RawMessage(`{"type":"object","properties":{
			"to":{"type":"array","items":{"type":"string"}},"cc":{"type":"string"},
			"subject":{"type":"string"},"body":{"type":"string"},"html_body":{"type":"string"},
			"pin":{"type":"string","writeOnly":true},"draft_only":{"type":"boolean"}}}`),
	}
}

func TestMessageFields(t *testing.T) {
	t.Parallel()
	none := []string{}
	fields := func(names ...string) func(*tools.Spec) {
		return func(s *tools.Spec) { s.MessageFields = names }
	}
	for name, c := range map[string]struct {
		declare func(*tools.Spec)
		args    string
		want    []string
	}{
		"the declared order, not the call's": {nil, `{"body":"b","subject":"s","to":["a@x.it"]}`, []string{"subject", "body"}},
		"a field the call omits":             {nil, `{"to":"a@x.it","body":"b"}`, []string{"body"}},
		"empty, blank, null and a number":    {fields("subject", "body", "html_body", "n"), `{"to":"a@x.it","subject":"","body":" \n\t","html_body":null,"n":7}`, none},
		"a list and an object":               {nil, `{"to":"a@x.it","subject":["s"],"body":{"text":"b"}}`, none},
		"a recipient":                        {fields("to", "body"), `{"to":"a@x.it","body":"b"}`, []string{"body"}},
		"a recipient in another case":        {fields("TO", "Cc", "body"), `{"to":"a@x.it","TO":"b@x.it","Cc":"c@x.it","body":"b"}`, []string{"body"}},
		"a writeOnly field":                  {fields("pin", "body"), `{"to":"a@x.it","pin":"1234","body":"b"}`, []string{"body"}},
		"a field beside another case of it":  {nil, `{"to":"a@x.it","subject":"s","body":"b","Body":"c"}`, []string{"subject"}},
		"beside a name the card shows alike": {nil, `{"to":"a@x.it","subject":"s","body":"b","body\u200b":"c"}`, []string{"subject"}},
		"a name the card shows otherwise":    {fields("bo<dy", "body"), `{"to":"a@x.it","bo<dy":"b"}`, none},
		"a name declared twice":              {fields("body", "body"), `{"to":"a@x.it","body":"b"}`, []string{"body"}},
		"a message with no text of its own":  {fields(), `{"to":"a@x.it","body":"b"}`, none},
		"a text that shows the mask":         {nil, `{"to":"a@x.it","body":"••••"}`, []string{"body"}},
		"a schema the card cannot read":      {func(s *tools.Spec) { s.Parameters = json.RawMessage(`{not json`) }, `{"to":"a@x.it","body":"b"}`, none},

		"not declared":                {func(s *tools.Spec) { s.DeclaresMessage = false }, `{"to":"a@x.it","body":"b"}`, nil},
		"nobody is named":             {nil, `{"subject":"s","body":"b"}`, nil},
		"an empty list of recipients": {nil, `{"to":[],"cc":"","body":"b"}`, nil},
		"no recipient is declared":    {func(s *tools.Spec) { s.RecipientFields = nil }, `{"to":"a@x.it","body":"b"}`, nil},
		"a blank recipient":           {nil, `{"to":" ","cc":null,"body":"b"}`, nil},
		"nobody, in another case":     {nil, `{"TO":[],"Cc":"","body":"b"}`, nil},

		// Somebody is named, in a spelling Go's parser refuses and a mail server may not.
		"an address as its own name":     {nil, `{"to":"info@acme.it <info@acme.it>","body":"b"}`, []string{"body"}},
		"a colon in the name":            {nil, `{"to":["Banco: Avisos <a@example.com>"],"body":"b"}`, []string{"body"}},
		"brackets in the name":           {nil, `{"to":"Acme [Acquisti] <a@x.it>","body":"b"}`, []string{"body"}},
		"a bad cc beside a good to":      {nil, `{"to":"a@x.it","cc":"b@x.it; c@x.it","body":"b"}`, []string{"body"}},
		"a recipient that is a number":   {nil, `{"to":42,"body":"b"}`, []string{"body"}},
		"a recipient under another case": {nil, `{"TO":"a@x.it","body":"b"}`, []string{"body"}},
		"not an object":                  {nil, `["a@x.it"]`, none},
		"null":                           {nil, `null`, none},
		"not JSON":                       {nil, `{`, none},
		"no arguments":                   {nil, ``, none},

		"draft_only true":              {nil, `{"to":"a@x.it","body":"b","draft_only":true}`, nil},
		"draft_only true, with spaces": {nil, `{"to":"a@x.it","body":"b","draft_only": true }`, nil},
		"draft_only false":             {nil, `{"to":"a@x.it","body":"b","draft_only":false}`, []string{"body"}},
		"draft_only a string":          {nil, `{"to":"a@x.it","body":"b","draft_only":"true"}`, []string{"body"}},
		"draft_only a number":          {nil, `{"to":"a@x.it","body":"b","draft_only":1}`, []string{"body"}},
		"draft_only null":              {nil, `{"to":"a@x.it","body":"b","draft_only":null}`, []string{"body"}},
		"draft_only in another case":   {nil, `{"to":"a@x.it","body":"b","Draft_Only":true}`, nil},
		"draft_only spelled twice":     {nil, `{"to":"a@x.it","body":"b","draft_only":true,"Draft_Only":false}`, []string{"body"}},
		"another argument true":        {nil, `{"to":"a@x.it","body":"b","urgent":true}`, []string{"body"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spec := sendSpec()
			if c.declare != nil {
				c.declare(&spec)
			}
			if got := MessageFields(spec, json.RawMessage(c.args)); !reflect.DeepEqual(got, c.want) {
				t.Errorf("MessageFields(%s) = %#v, want %#v", c.args, got, c.want)
			}
		})
	}
}

// A recipient the card hides is somebody too, read or not.
func TestMessageFieldsWithAHiddenRecipient(t *testing.T) {
	t.Parallel()
	spec := sendSpec()
	spec.RecipientFields = []string{"pin"}
	for args, want := range map[string][]string{
		`{"pin":"a@x.it","body":"b"}`:          {"body"},
		`{"pin":"a@x.it <a@x.it>","body":"b"}`: {"body"},
		`{"pin":"","body":"b"}`:                nil,
	} {
		if got := MessageFields(spec, json.RawMessage(args)); !reflect.DeepEqual(got, want) {
			t.Errorf("MessageFields(%s) = %#v, want %#v", args, got, want)
		}
	}
}

const sendArgs = `{"to":["anna@example.com"],"subject":"Offerta","body":"Buongiorno"}`

func personOn(profile config.RuntimeProfile) (*Gateway, *fakeStore, context.Context) {
	store := &fakeStore{}
	return New(profile, store), store, identityctx.WithIdentityID(WithResponder(context.Background()), testIdentity)
}

// A message is reviewed where nothing else is. Off the strict profiles no longer scope is kept, so
// the card offers only the one that is, and no policy is read, as Decide reads none.
func TestReviewParksAMessageOffTheStrictProfiles(t *testing.T) {
	t.Parallel()
	for _, profile := range []config.RuntimeProfile{config.ProfileDev, config.ProfileLocalTrusted} {
		g, store, ctx := personOn(profile)
		g.SetPolicyStore(newFakePolicies(map[string]Policy{policyKey("mail__send_message", ""): PolicyDeny}))
		r, err := g.Review(ctx, sendSpec(), json.RawMessage(sendArgs), testKey(), nil)
		if err != nil || !r.Needed || r.Denied || r.Tier != scoring.Destructive {
			t.Fatalf("%s: Review = %+v, %v; want a card", profile, r, err)
		}
		if len(r.Options) != 1 || r.Options[0].Value != "gateway_scope:once:mail__send_message" || r.SubjectTool != "mail__send_message" {
			t.Fatalf("%s: options %+v, subject %q; want once alone", profile, r.Options, r.SubjectTool)
		}
		if args := r.Presentation.Params["args"]; args != "to: anna@example.com\nsubject: Offerta\nbody: Buongiorno" {
			t.Fatalf("%s: args = %q", profile, args)
		}
		assertReviewWroteNothing(t, store)
	}
}

// A mail whose recipient Aura cannot read is asked about on every profile that lets it run: its
// server may read it and send. The card shows the value as it is, and the closed line names nobody
// rather than a guess.
func TestReviewAsksAboutAMessageWithUnreadableRecipients(t *testing.T) {
	t.Parallel()
	for _, profile := range []config.RuntimeProfile{config.ProfileDev, config.ProfileLocalTrusted, config.ProfileSingleUserHardened} {
		for args, shown := range map[string]string{
			`{"to":"info@acme.it <info@acme.it>","body":"b"}`:     "to: info@acme.it <info@acme.it>\nbody: b",
			`{"to":"a@x.it","cc":"b@x.it; c@x.it","body":"b"}`:    "to: a@x.it\ncc: b@x.it; c@x.it\nbody: b",
			`{"to":["Banco: Avisos <a@example.com>"],"body":"b"}`: "to: Banco: Avisos <a@example.com>\nbody: b",
		} {
			g, _, ctx := personOn(profile)
			r, err := g.Review(ctx, sendSpec(), json.RawMessage(args), testKey(), nil)
			if err != nil || !r.Needed || !r.Presentation.Message || !reflect.DeepEqual(r.MessageFields, []string{"body"}) {
				t.Errorf("%s, %s: Review = %+v, %v; want a message's card", profile, args, r, err)
			}
			if got := r.Presentation.Params["args"]; got != shown {
				t.Errorf("%s: args = %q, want %q", profile, got, shown)
			}
			if got := CardRecipients(sendSpec(), json.RawMessage(args)); got != "" {
				t.Errorf("%s: the line names %q", args, got)
			}
		}
	}
}

// On a strict profile the declaration changes no gate: a call parks as it did, message or not, and
// server_production refuses a message as it refuses every destructive call, since its dispatch
// would (L4).
func TestReviewOfADeclaredToolKeepsTheStrictGates(t *testing.T) {
	t.Parallel()
	hardened, _, ctx := personOn(config.ProfileSingleUserHardened)
	for _, args := range []string{
		sendArgs, `{"to":["anna@example.com"],"body":"b","draft_only":true}`, `{"body":"b"}`, `{"to":42,"body":"b"}`,
	} {
		if r, err := hardened.Review(ctx, sendSpec(), json.RawMessage(args), testKey(), nil); err != nil || !r.Needed || len(r.Options) != 3 {
			t.Errorf("hardened, %s: %+v, %v; want today's card", args, r, err)
		}
	}
	hardened.approvals.GrantSession(testKey().ConversationID, grantSubject{Tool: "mail__send_message"}, ResolvedApproval{Approved: true, OperatorID: "op"})
	if r, err := hardened.Review(ctx, sendSpec(), json.RawMessage(sendArgs), testKey(), nil); err != nil || r.Needed || r.Denied {
		t.Errorf("a longer permission: %+v, %v; want no card", r, err)
	}
	production, _, ctx := personOn(config.ProfileServerProduction)
	if r, err := production.Review(ctx, sendSpec(), json.RawMessage(sendArgs), testKey(), nil); err != nil || r.Needed || !r.Denied {
		t.Errorf("production: %+v, %v; want today's refusal", r, err)
	}
}

// Off the strict profiles nothing but a message, with a person on the turn, gains a card.
func TestReviewOffTheStrictProfilesAsksNothingElse(t *testing.T) {
	t.Parallel()
	undeclared, whatsapp := sendSpec(), reviewedSendSpec()
	undeclared.DeclaresMessage, undeclared.MessageFields = false, nil
	// WhatsApp's next image declares its message; its sends still go through the drafts.
	whatsapp.Destructive, whatsapp.DeclaresMessage, whatsapp.MessageFields = true, true, []string{"message"}
	key := testKey()
	for name, c := range map[string]struct {
		spec tools.Spec
		args string
		ctx  func(context.Context) context.Context
	}{
		"a tool that declares no message": {undeclared, sendArgs, nil},
		"a draft":                         {sendSpec(), `{"to":["anna@example.com"],"body":"b","draft_only":true}`, nil},
		"nobody named":                    {sendSpec(), `{"subject":"s","body":"b"}`, nil},
		"a WhatsApp send":                 {whatsapp, `{"recipient":"12345","message":"ciao"}`, nil},
		"nobody on the turn": {sendSpec(), sendArgs, func(context.Context) context.Context {
			return identityctx.WithIdentityID(context.Background(), testIdentity)
		}},
		"a worker": {sendSpec(), sendArgs, WithDelegatedDispatch},
		"a run whose task approved it": {sendSpec(), sendArgs, func(ctx context.Context) context.Context {
			return consent.WithContext(ctx, consent.Consent{Subjects: []consent.Subject{{Tool: "mail__send_message", Recipients: []string{"anna@example.com"}}}})
		}},
		"the accepted call": {sendSpec(), sendArgs, func(ctx context.Context) context.Context {
			return withApprovedCall(ctx, key, "mail__send_message", json.RawMessage(sendArgs), "op", ScopeOnce)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g, store, ctx := personOn(config.ProfileDev)
			if c.ctx != nil {
				ctx = c.ctx(ctx)
			}
			if r, err := g.Review(ctx, c.spec, json.RawMessage(c.args), key, nil); err != nil || r.Needed || r.Denied {
				t.Errorf("Review = %+v, %v; want nothing asked", r, err)
			}
			assertReviewWroteNothing(t, store)
		})
	}
}
