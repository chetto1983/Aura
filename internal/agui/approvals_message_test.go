package agui

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/google/uuid"
)

// A message says so on its item, with what the person may correct and its subject; "fields" is a
// list even when nothing can be edited. A call that is not one, and a question, carry no message.
func TestListApprovalsMarksAMessage(t *testing.T) {
	mail, invitation, deletion, question := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	// The card shows the text as it is (gatewayCard), and the closed line starts the same text.
	const subject = "use api_key=sk-supersecret"
	store := &fakeApprovalStore{
		pendings: []askuser.Pending{
			parkedPending(mail), parkedPending(invitation), parkedPending(deletion),
			{Token: question, Kind: "clarification", ToolCallID: "ask-1", Question: "Quale città?"},
		},
		titles: map[string]toolapprovals.Heading{
			mail:       {Title: "Send a message", Recipients: "anna@example.com", MessageFields: []string{"subject", "body"}, Subject: subject},
			invitation: {Title: "Respond to event", Recipients: "bruno@example.com", MessageFields: []string{}},
			deletion:   {Title: "Delete event", Recipients: "anna@example.com"},
		},
	}
	code, body, items := getTitledApprovals(t, store)
	if code != http.StatusOK || len(items) != 4 {
		t.Fatalf("GET /api/approvals = %d %s", code, body)
	}
	for token, want := range map[string]any{
		mail:       map[string]any{"fields": []any{"subject", "body"}, "subject": subject},
		invitation: map[string]any{"fields": []any{}, "subject": ""},
		deletion:   nil,
		question:   nil,
	} {
		got, present := items[token]["message"]
		if present != (want != nil) || !reflect.DeepEqual(got, want) {
			t.Errorf("message = %#v (present %v), want %#v", got, present, want)
		}
	}
}
