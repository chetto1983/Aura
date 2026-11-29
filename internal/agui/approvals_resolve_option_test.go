package agui

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/google/uuid"
)

// Ruling T12-C4: an accept of a parked call names one of the options its card stored. The cockpit
// sends an empty reply as an accept, so a destructive card answered by free text, or by nothing,
// is refused with 400 and reaches no runner. A decline needs no option.
func TestResolveOfAToolApprovalAcceptsOnlyAStoredOption(t *testing.T) {
	card := approvaltext.Presentation{Key: approvaltext.ShellKey, Params: map[string]string{
		"cwd": "/workspace", "command": "rm -rf build", "digest": "ab12",
	}}
	resumeContext, err := approvaltext.ToolApprovalContext("shell_exec", card)
	if err != nil {
		t.Fatal(err)
	}
	once, err := json.Marshal([]map[string]string{{"label": "Approve once", "value": "gateway_scope:once:shell_exec"}})
	if err != nil {
		t.Fatal(err)
	}
	pending := askuser.Pending{Kind: "approval", Question: "Approve shell_exec command?", ResumeContext: resumeContext, Options: once}

	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"an empty accept", `{"action":"accept","content":""}`, http.StatusBadRequest},
		{"an accept by free text", `{"action":"accept","content":"yes"}`, http.StatusBadRequest},
		{"an accept naming another card's option", `{"action":"accept","content":"gateway_scope:once:skill_manage delete"}`, http.StatusBadRequest},
		{"the stored option", `{"action":"accept","content":"gateway_scope:once:shell_exec"}`, http.StatusOK},
		{"a decline", `{"action":"decline"}`, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := &scriptedRunner{}
			srv := newResolveTestServer(t, run, &fakeApprovalStore{got: pending})
			code, body := postResolve(t, srv, uuid.Must(uuid.NewV7()).String(), tc.body)
			if code != tc.want {
				t.Fatalf("status = %d (%s), want %d", code, body, tc.want)
			}
			if submitted := run.gotAnswers != nil; submitted != (tc.want == http.StatusOK) {
				t.Fatalf("answers reached the runner = %v, want %v", submitted, tc.want == http.StatusOK)
			}
		})
	}

	t.Run("an ask_user approval keeps its free reply", func(t *testing.T) {
		run := &scriptedRunner{}
		srv := newResolveTestServer(t, run, &fakeApprovalStore{got: askuser.Pending{Kind: "approval", Question: "Procedo?"}})
		if code, body := postResolve(t, srv, uuid.Must(uuid.NewV7()).String(), `{"action":"accept","content":"sì"}`); code != http.StatusOK {
			t.Fatalf("status = %d (%s), want 200", code, body)
		}
	})
}
