package tools

import (
	"strings"
	"testing"
)

// Measured 2026-11-12 on the lab VM: asked to send a job's summary to someone else, the model
// scheduled an external notify route and confirmed that address, while the route reaches only the
// operator's own. The accepted card's answer says where the result really goes.
func TestTheApprovalCarriesWhereTheResultGoes(t *testing.T) {
	t.Parallel()
	store := &messageTaskStore{}
	tool := &TaskTool{Store: store, Destinations: &fakeDestinations{recipient: "393331112222"}}
	raw := withJobTools(t, `{"action":"schedule","kind":"agent_job",`+inTwoHours()+`,"payload":{"goal":"Riassumi la posta"},"notify":"whatsapp"}`)
	res, err := scheduleThroughCard(t, tool, trialCtx(t), raw)
	if err != nil {
		t.Fatalf("schedule: %v", err)
	}
	if want := "\nDelivers via whatsapp to 393331112222."; !strings.HasSuffix(res.Preview, want) || store.creates != 1 {
		t.Fatalf("result = %q, want it to end with %q", res.Preview, want)
	}
}

func TestTheDescriptionSaysNotifyReachesOnlyTheOperator(t *testing.T) {
	t.Parallel()
	desc := (&TaskTool{}).Spec().Description
	for _, want := range []string{
		"notify reaches only the operator",
		"sends it itself, with a send tool listed in tools together with that recipient",
	} {
		if !strings.Contains(desc, want) {
			t.Errorf("description lacks %q", want)
		}
	}
}
