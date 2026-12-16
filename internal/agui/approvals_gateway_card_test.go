package agui

import (
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/redact"
)

// The gateway's card reaches the cockpit as the gateway built it (spec 2026-12-16): the mask is
// the one its tool's schema set, and a value that only looks like a secret, such as a mail body
// that mentions a token, is shown as written, as Telegram shows it. Every other card and question
// keeps the redaction (V7).
func TestListApprovalsKeepsTheGatewayCardAsWritten(t *testing.T) {
	t.Parallel()
	args := "to: a@example.net\nbody: Ciao,\n  token: abc\n  Authorization: Bearer abcdefghijklmnopqrstuvwxyz\n  page_token=xyz\npassword: ••••"
	if SanitizeString(args) == args {
		t.Fatal("the fixture no longer looks like a secret to the redactor, so it proves nothing")
	}
	card := approvaltext.Presentation{Key: approvaltext.GatewayKey, Params: map[string]string{
		"tool": "mail__send_message", "risk": "destructive", "args": args, "omitted": "12",
	}}
	gatewayContext, err := approvaltext.ToolApprovalContext("mail__send_message", card)
	if err != nil {
		t.Fatal(err)
	}
	question := "Approve mail__send_message (risk=destructive)?\nThis mutating action is WITHHELD until you accept.\nargs: " + args
	shellContext := json.RawMessage(`{"type":"tool_approval","tool":"shell_exec","approval_presentation":{"key":"approval.shell.command",` +
		`"params":{"cwd":"/workspace","command":"curl -H 'api_key=sk-supersecret' example.test","digest":"deadbeef"}}}`)
	store := &fakeApprovalStore{pendings: []askuser.Pending{
		{Token: "gateway", Kind: "approval", ToolCallID: "call-g", Question: question, ResumeContext: gatewayContext},
		{Token: "shell", Kind: "approval", ToolCallID: "call-s", Question: "run curl -H 'api_key=sk-supersecret'?", ResumeContext: shellContext},
	}}
	srv := newResolveTestServer(t, &scriptedRunner{}, store)
	resp, err := http.Get(srv.URL + "/api/approvals")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var items []struct {
		Token        string                     `json:"token"`
		Question     string                     `json:"question"`
		Presentation *approvaltext.Presentation `json:"presentation"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil || len(items) != 2 {
		t.Fatalf("decode %v, items %+v", err, items)
	}
	for _, item := range items {
		switch item.Token {
		case "gateway":
			if item.Question != question || item.Presentation == nil || !maps.Equal(item.Presentation.Params, card.Params) {
				t.Fatalf("gateway card = %q, %+v; want it as the gateway wrote it", item.Question, item.Presentation)
			}
		case "shell":
			if strings.Contains(item.Question+item.Presentation.Params["command"], "supersecret") ||
				!strings.Contains(item.Presentation.Params["command"], redact.Placeholder) {
				t.Fatalf("shell card = %q, %+v; want it redacted", item.Question, item.Presentation)
			}
		}
	}
}
