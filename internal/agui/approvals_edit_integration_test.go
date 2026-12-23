//go:build db_integration

package agui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/activity"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// mailSpec is a mail server's send as the bridge leaves it.
func mailSpec() *tools.Spec {
	spec := (&parkedSkill{}).Spec()
	spec.Name, spec.Title = "mail__send_message", "Send a message"
	spec.Destructive, spec.RecipientFields = true, []string{"to"}
	spec.DeclaresMessage, spec.MessageFields = true, []string{"subject", "body"}
	return &spec
}

func (h *parkedHTTP) get(path string) (int, string) {
	h.t.Helper()
	resp, err := http.Get(h.srv.URL + path)
	if err != nil {
		h.t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatalf("read %s: %v", path, err)
	}
	return resp.StatusCode, string(raw)
}

// A mail corrected in its card, as the cockpit does it: the whole texts read, a refused edit, the
// accept with the new text, the send. The live stream, the reloaded thread and the Activity panel
// then all say what was edited, and the model reads it with the result.
func TestAMailIsCorrectedInItsCardOverHTTP(t *testing.T) {
	long := strings.Repeat("Buongiorno Anna, in allegato l'offerta.\n", 600) + "A presto\u200b"
	args, err := json.Marshal(map[string]string{"to": "anna@example.com", "subject": "Offerta", "body": long})
	if err != nil {
		t.Fatal(err)
	}
	h := newParkedHTTP(t, false, &parkedSkill{spec: mailSpec()},
		gatedRound(agenttest.MakeToolCall("M", "mail__send_message", string(args))), answerWith("F", "Inviata."))
	h.run(h.userRun("scrivi ad Anna"))
	token := h.cards()["M"]

	code, body := h.get("/api/approvals/" + token + "/message")
	var message struct {
		Fields []struct{ Name, Value string }
	}
	if err := json.Unmarshal([]byte(body), &message); err != nil || code != http.StatusOK || len(message.Fields) != 2 || message.Fields[1].Value != long {
		t.Fatalf("GET message = %d %.200s, %v; want the whole body", code, body, err)
	}

	resolve := func(edits string) (int, string) {
		return h.post("/api/approvals/"+token+"/resolve", `{"action":"accept","content":"`+h.firstOption(token)+`","edits":`+edits+`}`)
	}
	for edits, want := range map[string]string{
		`{"to":"eve@example.com"}`:             `{"error":"the edit was refused","reason":"not_editable","field":"to"}`,
		`{"subject":"Nuova","body":" \u200b"}`: `{"error":"the edit was refused","reason":"empty","field":"body"}`,
		`{"body":"a","body":"b"}`:              `{"error":"the edit was refused","reason":"repeated","field":"body"}`,
	} {
		if code, body := resolve(edits); code != http.StatusBadRequest || strings.TrimSpace(body) != want {
			t.Fatalf("resolve with %s = %d %s, want 400 %s", edits, code, body, want)
		}
	}
	if len(h.cards()) != 1 || len(h.skill.runs()) != 0 {
		t.Fatal("a refused edit took the card away or sent the mail")
	}

	if code, body := resolve(`{"subject":"Offerta aggiornata"}`); code != http.StatusOK || strings.TrimSpace(body) != `{"outcome":"continue","remaining":0}` {
		t.Fatalf("resolve = %d %s", code, body)
	}
	if code, _ := h.get("/api/approvals/" + token + "/message"); code != http.StatusNotFound {
		t.Fatalf("the texts of an answered card = %d, want 404", code)
	}
	stream := h.run(h.continueRun())
	want, _ := json.Marshal(map[string]string{"to": "anna@example.com", "subject": "Offerta aggiornata", "body": long})
	if !h.skill.ranOnly(string(want)) {
		t.Fatalf("sent %.300v, want the new subject and the whole body as it was", h.skill.runs())
	}

	const edits = `[{"name":"subject","value":"Offerta aggiornata"}]`
	frame := `"name":"aura.tool_edits","value":{"edits":` + edits + `,"tool_call_id":"M"}`
	start, edited, end := strings.Index(stream, "TOOL_CALL_ARGS"), strings.Index(stream, frame), strings.Index(stream, "TOOL_CALL_END")
	if start < 0 || edited < start || end < edited {
		t.Fatalf("the stream names the edits at %d, between %d and %d", edited, start, end)
	}
	_, thread := h.get("/threads/" + h.convID + "/messages")
	if !strings.Contains(thread, `"parked":true,"edits":`+edits) || !strings.Contains(thread, `\"subject\":\"Offerta\"`) || strings.Contains(thread, "The operator edited") {
		t.Fatalf("the thread = %.2000s; want the model's own call, its edits, and no note", thread)
	}
	reqs := h.client.RecordedRequests()
	note := regexp.MustCompile(`\A<aura_note nonce="[0-9a-f]{16}">The operator edited your message before approving it\. These fields differ from your call:\nsubject = "Offerta aggiornata"</aura_note>\n<tool_output `)
	if answers := toolMessages(reqs[len(reqs)-1], "M"); len(answers) != 1 || !note.MatchString(answers[0]) {
		t.Fatalf("the model read %q", answers)
	}

	decided, err := toolapprovals.NewStore(h.pool).DecidedBetween(context.Background(), localIdentityID, time.Now().Add(-time.Minute), time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range decided {
		if d.ConversationID != h.convID {
			continue
		}
		row := activityRowsWire([]activity.Row{{Kind: "approval", Edits: d.Edits, Details: d.Details}})[0]
		if !reflect.DeepEqual(row.Edits, []messageEdit{{Name: "subject", Value: "Offerta aggiornata"}}) || !strings.Contains(row.Details, "subject: Offerta aggiornata") || d.OmittedChars == 0 {
			t.Fatalf("activity = %+v; want the edit, and the card with the new subject and its cut body still counted", row)
		}
		return
	}
	t.Fatal("the decided card is not in the history")
}
