//go:build db_integration

package crmserver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/crm/crmtest"
	auramcp "github.com/chetto1983/aura/internal/mcp"
)

// longest is how many bytes a formatted text may have.
const longest = 200_000

func asText(text string) string {
	written, _ := json.Marshal(text)
	return string(written)
}

// The longest note arrives, though JSON writes six bytes for each of its marks, and one that is longer is
// refused in words, and not at the door.
func TestTheLongestNoteArrives(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	most := "<p>uno" + strings.Repeat("&amp;", (longest-10)/5) + "</p>"
	note := func(text string) string {
		return `{"title":"` + strings.Repeat("&", 250) + `","custom_fields":{"body":` + asText(text) + `}}`
	}
	_, said := c.call(t, c.person, "create-note-tool", note(most))
	if attributes, _ := shownFields(t, said); attributes["custom_fields"].(map[string]any)["body"] != most {
		t.Errorf("it is not read back as it was sent: %.300s", said)
	}
	for name, text := range map[string]string{
		"one letter more": most + "a", "nothing but marks": strings.Repeat("&", longest),
	} {
		if refused, said := c.call(t, c.person, "create-note-tool", note(text)); !refused || !strings.HasSuffix(said, ": è troppo lungo: al massimo 200 KB, dividilo in più parti.") {
			t.Errorf("%s: refused %t, %.300s", name, refused, said)
		}
	}
}

// A page of the longest notes, with a mark every few letters, arrives at Aura's own client. If it did not, one
// person's notes would close the page to everybody.
func TestAPageOfTheLongestNotesArrives(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	model := c.made("create-note-tool", `{"title":"Una riga","custom_fields":{"body":`+
		asText(`<p>Rossi &amp; <b>figli</b></p><p>"7"</p><p><a href="/x">qui</a></p>`)+`}}`)
	line := c.value(model, "body", "text_value")
	text := strings.Repeat(line, longest/len(line))
	// One is saved and its rows copied: the reading is what is proved, and 25 saves of this size take a minute.
	saved := c.made("create-note-tool", `{"title":"Lunga 0","custom_fields":{"body":`+asText(text)+`}}`)
	c.run(`INSERT INTO notes SELECT (jsonb_populate_record(n, jsonb_build_object('id', 'lunga' || lpad(i::text, 21, '0'), 'title', 'Lunga ' || i))).*
		FROM notes n, generate_series(1, 24) i WHERE n.id = $1`, saved)
	c.run(`INSERT INTO custom_field_values SELECT (jsonb_populate_record(v, jsonb_build_object('id', 'lunghi' || lpad(i::text, 20, '0'), 'entity_id', 'lunga' || lpad(i::text, 21, '0')))).*
		FROM custom_field_values v, generate_series(1, 24) i WHERE v.entity_id = $1`, saved)
	server := auramcp.ManagedServer{Type: string(auramcp.ServerTypeStreamableHTTP), URL: c.url + "/mcp", Env: []string{
		"MCP_BEARER_TOKEN=" + c.tokens[c.person], "MCP_HEADER_X_AURA_IDENTITY_ROLE=admin",
	}}
	session, err := auramcp.OpenSDKSession(t.Context(), "crm", server, auramcp.EgressPolicy{}, auramcp.SessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	answered, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "list-notes-tool", Arguments: map[string]any{
		"per_page": 25, "filter": map[string]any{"title": map[string]any{"$contains": "Lunga"}},
	}})
	if err != nil {
		t.Fatalf("the page does not arrive: %v", err)
	}
	page, _ := auramcp.DecodeToolPayload(answered)
	var listed struct {
		Items []struct {
			Attributes struct {
				Fields struct{ Body string } `json:"custom_fields"`
			}
		}
	}
	if err := json.Unmarshal([]byte(page.Text), &listed); err != nil || len(listed.Items) != 25 {
		t.Fatalf("%d notes, %v", len(listed.Items), err)
	}
	for i, item := range listed.Items {
		if strings.Count(item.Attributes.Fields.Body, "figli") != longest/len(line) {
			t.Errorf("note %d has %d bytes", i, len(item.Attributes.Fields.Body))
		}
	}
	// Marks as themselves: Aura looks in the text for the links to files, and the page is half as long.
	if strings.Contains(page.Text, `\u003c`) || strings.Contains(page.Text, `\u0026`) {
		t.Error("the marks are written in six bytes")
	}
	t.Logf("%s: %d bytes as text, %d as JSON", line, len(page.Text), len(page.Structured))
}

// A text longer than ours that an old installation kept is read whole, and stays when a save or an import's row sends it
// back as it was read. Changed, it has to become short enough.
func TestALongerStoredTextStays(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	long := strings.Repeat("<p>L&#039;altra riga</p>\n", 15_000)
	note := c.made("create-note-tool", `{"title":"Di prima","custom_fields":{"body":"corta"}}`)
	company := c.saved(http.StatusCreated, "companies", "lunga.example", `"name":"Lunga Srl","custom_fields":{"profilo":"corta"}`)
	for _, id := range []string{note, company} {
		c.run(`UPDATE custom_field_values SET text_value = $2 WHERE entity_id = $1 AND text_value = '<p>corta</p>'`, id, long)
	}
	attributes, _ := shownFields(t, c.ok("get-note-tool", `{"id":"`+note+`"}`))
	read, _ := attributes["custom_fields"].(map[string]any)["body"].(string)
	if read != strings.ReplaceAll(long, "&#039;", "'") {
		t.Fatalf("read as %d bytes of %d", len(read), len(long))
	}
	before := crmtest.Rows(t, c.pool)
	c.ok("update-note-tool", `{"id":"`+note+`","custom_fields":{"body":`+asText(read)+`}}`)
	c.ok("update-note-tool", `{"id":"`+note+`","custom_fields":{"body":`+asText(long)+`}}`)
	c.saved(http.StatusOK, "companies", "lunga.example", `"name":"Lunga Srl"`)
	c.untouched(before, "a long text sent back")
	c.ok("update-note-tool", `{"id":"`+note+`","title":"Altro titolo","custom_fields":{"body":`+asText(read)+`}}`)
	if kept := c.value(note, "body", "text_value"); kept != long {
		t.Errorf("%d bytes are kept", len(kept))
	}
	const words = "è troppo lungo: al massimo 200 KB"
	c.refused("update-note-tool", `{"id":"`+note+`","custom_fields":{"body":`+asText(read+"<p>x</p>")+`}}`, words)
	c.refused("create-note-tool", `{"title":"Copia","custom_fields":{"body":`+asText(read)+`}}`, words)
	other := c.made("create-note-tool", `{"title":"Altra"}`)
	c.refused("update-note-tool", `{"id":"`+other+`","custom_fields":{"body":`+asText(read)+`}}`, words)
	c.ok("update-note-tool", `{"id":"`+note+`","custom_fields":{"body":"corta di nuovo"}}`)
}

type oneToken string

func (o oneToken) AccessToken(context.Context, string) (string, error) { return string(o), nil }

// Aura reads the answer to a row of the company with the longest text there is, each of whose hard blanks is
// answered in eleven bytes.
func TestAuraReadsTheLongestAnswerToARow(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	most := "<p>" + strings.Repeat("\u00a0", (longest-8)/2) + "a</p>"
	upserter := mcptools.NewCRMUpserter(c.url, "crm", oneToken(c.tokens[c.person]), nil)
	for _, want := range []int{http.StatusCreated, http.StatusOK} {
		answer, err := upserter.Upsert(t.Context(), "companies", "lunghissima.example", map[string]any{
			"name": "Lunghissima Srl", "custom_fields": map[string]any{"profilo": most},
		})
		if err != nil || answer.Status != want || len(answer.Body) < 1<<20 {
			t.Fatalf("%d, %d bytes, %v; want %d", answer.Status, len(answer.Body), err, want)
		}
	}
}
