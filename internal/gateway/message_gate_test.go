package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/identityctx"
)

const (
	anna = "393331234567"
	hers = `{"recipient":"393331234567","message":"ok"}`
)

var everyProfile = append([]config.RuntimeProfile{config.ProfileServerProduction}, allProfiles...)

// A message leaves by one of four ways: the approval of this call, a longer permission, the claim of
// its scheduled review, its task's consent. The strict profiles read the first two in their own
// order, and server_production trusts no approver.
func TestTheFourWaysAMessageLeaves(t *testing.T) {
	t.Parallel()
	spec, args, key := whatsAppSendSpec(), json.RawMessage(hers), testKey()
	person := identityctx.WithIdentityID(WithResponder(t.Context()), testIdentity)
	claim := reviewedSendClaim(t, key, args)
	claim.RegisteredToolName = spec.Name
	const hardened, production = config.ProfileSingleUserHardened, config.ProfileServerProduction
	for name, c := range map[string]struct {
		ctx    context.Context
		grant  bool
		denied map[config.RuntimeProfile]string
	}{
		"the approval of this call": {ctx: withApprovedCall(person, key, spec.Name, args, testIdentity, ScopeOnce),
			denied: map[config.RuntimeProfile]string{production: RefusalNoApprover}},
		"a longer permission": {ctx: person, grant: true, denied: map[config.RuntimeProfile]string{
			production: RefusalNoApprover, config.ProfileDev: RefusalNotParked, config.ProfileLocalTrusted: RefusalNotParked}},
		"the claim of a scheduled review": {ctx: WithReviewedMessageDraft(identityctx.WithIdentityID(t.Context(), claim.IdentityID), claim)},
		"the task's consent":              {ctx: consentRun(consent.Subject{Tool: spec.Name, Recipients: []string{anna}})},
		"none, with a person": {ctx: person, denied: map[config.RuntimeProfile]string{
			production: RefusalNoApprover, hardened: RefusalNotParked, config.ProfileDev: RefusalNotParked, config.ProfileLocalTrusted: RefusalNotParked}},
		"none, from a worker": {ctx: tools.WithDelegatedDispatch(person), denied: map[config.RuntimeProfile]string{
			production: RefusalNoApprover, hardened: RefusalNoApprover, config.ProfileDev: RefusalNotParked, config.ProfileLocalTrusted: RefusalNotParked}},
		"a worker with its parent's approval": {ctx: tools.WithDelegatedDispatch(withApprovedCall(person, key, spec.Name, args, testIdentity, ScopeOnce)),
			denied: map[config.RuntimeProfile]string{
				production: RefusalNoApprover, hardened: RefusalNoApprover, config.ProfileDev: RefusalNotParked, config.ProfileLocalTrusted: RefusalNotParked}},
		"the approval of another text": {ctx: withApprovedCall(person, key, spec.Name, whatsAppTo("39000"), testIdentity, ScopeOnce), denied: map[config.RuntimeProfile]string{
			production: RefusalNoApprover, hardened: RefusalNotParked, config.ProfileDev: RefusalNotParked, config.ProfileLocalTrusted: RefusalNotParked}},
	} {
		for _, profile := range everyProfile {
			store := &fakeStore{}
			g := New(profile, store)
			if c.grant {
				g.SetGrantStore(grantedFor(spec, args))
			}
			v, err := g.Decide(c.ctx, spec, args, key)
			code := c.denied[profile]
			if err != nil || (v.Decision == Allow) != (code == "") || v.RefusalCode != code || (code != "" && (!v.Refusal || v.Reason == "")) {
				t.Errorf("%s, %s: %+v, %v; want the refusal %q", name, profile, v, err, code)
			}
			if wrote := len(store.calls()) + len(store.reserves()); (wrote == 1) != profile.Strict() {
				t.Errorf("%s, %s: %d rows; want one on a strict profile and none elsewhere", name, profile, wrote)
			}
		}
	}
	var absent *Gateway
	if v, err := absent.Decide(person, spec, args, key); err != nil || v.Decision != Deny {
		t.Errorf("no gateway = %+v, %v; want refused", v, err)
	}
}

// An older image declares nothing, so Aura cannot tell its sends from its reads and runs none of its
// tools that may send, whoever approved: not with an accept, a grant or a task's consent.
func TestAnUndeclaredSendNeverRuns(t *testing.T) {
	t.Parallel()
	send, file := whatsAppSendSpec(), whatsAppFileSpec()
	for _, spec := range []*tools.Spec{&send, &file} {
		spec.DeclaresMessage, spec.MessageFields, spec.RecipientFields = false, nil, nil
	}
	harmless := whatsAppSendSpec()
	harmless.DeclaresMessage, harmless.Destructive = false, false // a wrong annotation
	args, key := json.RawMessage(hers), testKey()
	for _, spec := range []tools.Spec{send, file, harmless} {
		person := withApprovedCall(identityctx.WithIdentityID(WithResponder(t.Context()), testIdentity), key, spec.Name, args, testIdentity, ScopeAlways)
		for _, ctx := range []context.Context{person, headlessContext(), consentRun(consent.Subject{Tool: spec.Name})} {
			for _, profile := range everyProfile {
				g := New(profile, &fakeStore{})
				g.SetGrantStore(grantedFor(spec, args))
				if v, err := g.Decide(ctx, spec, args, key); err != nil || v.Decision != Deny ||
					v.RefusalCode != RefusalMessageReview || !strings.Contains(v.Reason, "needs an update") {
					t.Errorf("%s, %s: %+v, %v; want refused, saying the server needs an update", spec.TrustedRecipeTool, profile, v, err)
				}
			}
		}
	}
}

// After a message that may have gone out, the same tool sends nothing else to one of its people,
// approved or not, until the person writes. Another person and another tool are not held.
func TestAMessageThatRepeatsAnUnconfirmedOne(t *testing.T) {
	t.Parallel()
	conv := testKey().ConversationID
	mail := sendSpec()
	for name, c := range map[string]struct {
		spec          tools.Spec
		first, second string
		refused       bool
	}{
		"another text":                    {whatsAppSendSpec(), hers, `{"recipient":"393331234567","message":"other"}`, true},
		"a number, then its JID":          {whatsAppSendSpec(), hers, `{"recipient":"393331234567@s.whatsapp.net","message":"ok"}`, true},
		"a number, then spaces and plus":  {whatsAppSendSpec(), hers, `{"recipient":" +39 333 1234567 ","message":"ok"}`, true},
		"the same group":                  {whatsAppSendSpec(), `{"recipient":"1203@g.us","message":"ok"}`, `{"recipient":"1203@g.us","message":"ok"}`, true},
		"another person":                  {whatsAppSendSpec(), hers, `{"recipient":"393330000000","message":"ok"}`, false},
		"one person among several":        {mail, `{"to":["anna@example.com"],"cc":["bea@example.com"],"body":"b"}`, `{"to":["carla@example.com"],"cc":["Bea@Example.com"],"body":"c"}`, true},
		"first recipients it cannot read": {mail, `{"to":42,"body":"b"}`, `{"to":["carla@example.com"],"body":"c"}`, true},
		"then recipients it cannot read":  {mail, `{"to":["anna@example.com"],"body":"b"}`, `{"to":42,"body":"c"}`, true},
	} {
		for _, profile := range everyProfile {
			g := New(profile, &fakeStore{})
			person := identityctx.WithIdentityID(WithResponder(t.Context()), testIdentity)
			args := json.RawMessage(c.second)
			accepted := withApprovedCall(person, testKey(), c.spec.Name, args, testIdentity, ScopeOnce)
			held := func(when string, want bool) {
				t.Helper()
				v, err := g.Decide(accepted, c.spec, args, testKey())
				if err != nil || (v.RefusalCode == RefusalUnconfirmedSend) != want {
					t.Errorf("%s, %s, %s: %+v, %v; want refused as a repeat: %v", name, profile, when, v, err, want)
				}
			}
			g.SendUnconfirmed(person, conv, c.spec, json.RawMessage(c.first))
			held("after it", c.refused)
			g.PersonWrote("another conversation")
			held("after a word elsewhere", c.refused)
			g.PersonWrote(conv)
			held("after the person wrote", false)
		}
	}

	g := New(config.ProfileDev, &fakeStore{})
	person := identityctx.WithIdentityID(WithResponder(t.Context()), testIdentity)
	g.SendUnconfirmed(person, conv, whatsAppSendSpec(), json.RawMessage(hers))
	file := withApprovedCall(person, testKey(), whatsAppFileSpec().Name, json.RawMessage(hers), testIdentity, ScopeOnce)
	if v, _ := g.Decide(file, whatsAppFileSpec(), json.RawMessage(hers), testKey()); v.Decision != Allow {
		t.Errorf("another tool = %+v, want allowed", v)
	}
	g.EvictSession(conv)
	if len(g.unconfirmed.sends) != 0 {
		t.Errorf("a deleted conversation keeps %v", g.unconfirmed.sends)
	}
}

// Nobody writes in a scheduled run: its unconfirmed send holds the run, not the task's next one nor
// the chat it was asked in.
func TestAnUnconfirmedSendOfARunHoldsThatRun(t *testing.T) {
	t.Parallel()
	g, conv, args := New(config.ProfileSingleUserHardened, &fakeStore{}), testKey().ConversationID, json.RawMessage(hers)
	run := func(id string) context.Context {
		return tools.WithToolCallContext(consentRun(consent.Subject{Tool: whatsAppSendSpec().Name, Recipients: []string{anna}}), "agent_job-"+id, "c", "", 0)
	}
	g.SendUnconfirmed(run("1"), conv, whatsAppSendSpec(), args)
	if v, _ := g.Decide(run("1"), whatsAppSendSpec(), args, testKey()); v.RefusalCode != RefusalUnconfirmedSend {
		t.Errorf("the same run = %+v, want refused as a repeat", v)
	}
	if v, _ := g.Decide(run("2"), whatsAppSendSpec(), args, testKey()); v.Decision != Allow {
		t.Errorf("the next run = %+v, want allowed", v)
	}
	if g.repeatsUnconfirmed(t.Context(), conv, whatsAppSendSpec(), args) {
		t.Error("the run's send holds the chat")
	}
	g.EvictSession(conv)
	if len(g.unconfirmed.sends) != 0 {
		t.Errorf("a deleted conversation keeps %v", g.unconfirmed.sends)
	}
}
