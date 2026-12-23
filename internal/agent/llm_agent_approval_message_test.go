package agent

import (
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
)

// newMessageFixture is a parkFixture with a mail send, declared as the bridge leaves it.
func newMessageFixture(t *testing.T, calls ...llm.ToolCall) *parkFixture {
	t.Helper()
	f := newParkFixture(t, true, callsRound(calls...))
	spec := fixtureSpec("mail__send_message", true)
	spec.Destructive, spec.RecipientFields = true, []string{"to"}
	spec.DeclaresMessage, spec.MessageFields, spec.MessageUnless = true, []string{"subject", "body"}, []string{"draft_only"}
	f.agent.registry.Register(&parkTool{spec: spec, log: f.log})
	return f
}

// The parked approval says what the person may correct, call by call: a message with text, one with
// nothing to edit, a saved draft that is no message and a deletion, in one batch.
func TestParkedApprovalCarriesTheMessageFields(t *testing.T) {
	f := newMessageFixture(t,
		toolCall("M1", "mail__send_message", `{"to":"a@example.com","body":"b","subject":"s"}`),
		toolCall("M2", "mail__send_message", `{"to":"a@example.com"}`),
		toolCall("M3", "mail__send_message", `{"to":"a@example.com","body":"b","draft_only":true}`),
		toolCall("G", "skill_manage", gatedDeleteArgs),
	)
	pauses := pausesIn(f.run(t, personCtx()))
	want := [][]string{{"subject", "body"}, {}, nil, nil}
	if len(pauses) != len(want) {
		t.Fatalf("pauses = %+v, want %d cards", pauses, len(want))
	}
	for i, fields := range want {
		a := pauses[i].Approval
		if a == nil || !reflect.DeepEqual(a.MessageFields, fields) || a.Presentation.Message != (fields != nil) {
			t.Errorf("card %d = %+v, want the fields %#v", i, a, fields)
		}
	}
}

// Off the strict profiles the person is asked about the message and nothing else.
func TestAMessageParksOffTheStrictProfiles(t *testing.T) {
	for _, profile := range []config.RuntimeProfile{config.ProfileDev, config.ProfileLocalTrusted} {
		f := newMessageFixture(t,
			toolCall("G", "skill_manage", gatedDeleteArgs),
			toolCall("M", "mail__send_message", `{"to":"a@example.com","body":"b"}`),
		)
		f.agent.gateway = gateway.New(profile, &fakeReserveStore{})
		pauses := pausesIn(f.run(t, personCtx()))
		if len(pauses) != 1 || pauses[0].ToolCallID != "M" || pauses[0].Approval == nil || len(pauses[0].Options) != 1 {
			t.Fatalf("%s: pauses = %+v, want the message alone, offering once", profile, pauses)
		}
		if ran := f.log.entries(); !reflect.DeepEqual(ran, []string{"skill_manage " + gatedDeleteArgs}) {
			t.Fatalf("%s: ran %v, want the call no profile here gates and not the message", profile, ran)
		}
	}
}

// A batch that ends the turn is not the gateway source's to park (D14), and off the strict profiles
// no dispatch would refuse the message instead: the terminal's own rule must keep it from leaving.
func TestAMessageBesideTheFinalAnswerDoesNotLeave(t *testing.T) {
	for _, profile := range []config.RuntimeProfile{config.ProfileDev, config.ProfileLocalTrusted, config.ProfileSingleUserHardened} {
		f := newMessageFixture(t,
			toolCall("M", "mail__send_message", `{"to":"a@example.com","body":"b"}`),
			toolCall("F", terminalTool, `{"text":"Fatto."}`),
		)
		f.agent.gateway = gateway.New(profile, &fakeReserveStore{})
		evs := f.run(t, personCtx())
		if ran := f.log.entries(); len(ran) != 0 {
			t.Errorf("%s: %v ran with nobody asked", profile, ran)
		}
		if pauses := pausesIn(evs); len(pauses) != 0 {
			t.Errorf("%s: pauses = %+v, want none", profile, pauses)
		}
	}
}

// A WhatsApp send is held on the same card as a mail, on every profile: its text can be corrected,
// a file and a reaction show none, and nothing leaves.
func TestAWhatsAppSendParksOnTheApprovalCard(t *testing.T) {
	whatsApp := func(f *parkFixture, tool string, fields ...string) {
		spec := fixtureSpec("wa__"+tool, true)
		spec.TrustedRecipeSource, spec.TrustedRecipeTool = "recipe:whatsapp", tool
		spec.Destructive, spec.RecipientFields = true, []string{"recipient"}
		spec.DeclaresMessage, spec.MessageFields = true, append([]string{}, fields...)
		f.agent.registry.Register(&parkTool{spec: spec, log: f.log})
	}
	for _, profile := range []config.RuntimeProfile{config.ProfileDev, config.ProfileLocalTrusted, config.ProfileSingleUserHardened} {
		t.Run(string(profile), func(t *testing.T) {
			f := newParkFixture(t, true, callsRound(
				toolCall("text", "wa__send_message", `{"recipient":"393330000000","message":"Ci vediamo alle 9"}`),
				toolCall("file", "wa__send_file", `{"recipient":"120363000000000000@g.us","media_path":"/workspace/a.pdf"}`),
				toolCall("reaction", "wa__send_reaction", `{"recipient":"393330000000@s.whatsapp.net","message_id":"1","emoji":"👍"}`),
			))
			whatsApp(f, "send_message", "message")
			whatsApp(f, "send_file")
			whatsApp(f, "send_reaction")
			f.agent.gateway = gateway.New(profile, &fakeReserveStore{})
			pauses := pausesIn(f.run(t, personCtx()))
			want := []struct {
				recipients string
				fields     []string
			}{
				{"393330000000", []string{"message"}},
				{"120363000000000000@g.us", []string{}},
				{"393330000000", []string{}},
			}
			if len(pauses) != len(want) {
				t.Fatalf("pauses = %+v, want three cards", pauses)
			}
			for i, w := range want {
				a := pauses[i].Approval
				if a == nil || a.Recipients != w.recipients || !reflect.DeepEqual(a.MessageFields, w.fields) || !a.Presentation.Message {
					t.Errorf("card %d = %+v, want %+v", i, a, w)
				}
			}
			if ran := f.log.entries(); len(ran) != 0 {
				t.Fatalf("ran %v with nobody asked", ran)
			}
		})
	}
}
