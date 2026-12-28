package mcptools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/text/unicode/norm"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/mcp"
)

// crmShowFixture answers Relaticle's show tools as the pinned image does, from records by id; an
// unknown id answers isError, as BaseShowTool's "not found" does.
func crmShowFixture(t *testing.T, records map[string]map[string]any, policy bridgePolicy) map[string]tools.Tool {
	t.Helper()
	srv, server := newInMemoryMounted(t)
	show := func(_ context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		var args struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(req.Params.Arguments, &args)
		attrs, ok := records[args.ID]
		if !ok {
			return &sdkmcp.CallToolResult{IsError: true, Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "not found"}}}, nil
		}
		body, _ := json.Marshal(map[string]any{"data": map[string]any{"id": args.ID, "attributes": attrs}})
		return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: string(body)}}}, nil
	}
	var advertised []*sdkmcp.Tool
	for _, entity := range crmEntities {
		server.AddTool(mustTool(entity.Show, "", nil, nil), show)
		advertised = append(advertised, mustTool(entity.Delete, "", nil, nil))
	}
	advertised = append(advertised, mustTool("update-opportunity-tool", "", nil, nil))
	byName := map[string]tools.Tool{}
	for _, tool := range bridgeToolsWithPolicy("crm", srv, advertised, time.Second, policy) {
		byName[tool.(*bridgedTool).name] = tool
	}
	return byName
}

func describe(t *testing.T, tool tools.Tool, args string) string {
	t.Helper()
	describer, ok := tool.(tools.ApprovalDescriber)
	if !ok {
		t.Fatal("a bridged tool is not an ApprovalDescriber")
	}
	got, err := describer.DescribeForApproval(context.Background(), json.RawMessage(args))
	if err != nil {
		t.Fatalf("DescribeForApproval(%s): %v", args, err)
	}
	return got
}

// A CRM delete's card says which record goes, by its name and never by its id, and says so when
// the name shows nothing. The id it reads is the one Execute sends: the last exact "id", never a
// key in another case. A call it cannot read an id from is not described, so its card keeps the
// arguments.
func TestCRMDeleteCardNamesTheRecord(t *testing.T) {
	long := strings.Repeat("lungo ", 30)
	byName := crmShowFixture(t, map[string]map[string]any{
		"01opp":   {"name": "Impianto fotovoltaico [aura-misura]"},
		"01tsk":   {"title": "Richiamare Laura"},
		"01co":    {"name": long},
		"01deal":  {"name": long},
		"01blank": {"name": "\u200b \u202e\n"},
		"01marks": {"name": "<\"&>"},
		"01num":   {"name": 7},
		"01lines": {"name": " Rossi\n\u200bSpa "},
		"01other": {"name": "Un'altra"},
	}, bridgePolicy{recipeSource: mcp.SourceRecipeCRM})

	cases := []struct{ tool, args, want string }{
		{"delete-opportunity-tool", `{"id":"01opp"}`, "trattativa «Impianto fotovoltaico [aura-misura]»"},
		{"delete-task-tool", `{"id":"01tsk"}`, "attività «Richiamare Laura»"},
		{"delete-people-tool", `{"id":"01gone"}`, "persona, nome non leggibile"},
		{"delete-company-tool", `{"id":"01blank"}`, "azienda, nome non leggibile"},
		{"delete-company-tool", `{"id":"01marks"}`, "azienda, nome non leggibile"},
		{"delete-company-tool", `{"id":"01num"}`, "azienda, nome non leggibile"},
		{"delete-company-tool", `{"id":"01lines"}`, "azienda «Rossi Spa»"},
		{"delete-opportunity-tool", `{"id":"01opp","ID":"01other"}`, "trattativa «Impianto fotovoltaico [aura-misura]»"},
		{"delete-opportunity-tool", `{"id":"01other","id":"01opp"}`, "trattativa «Impianto fotovoltaico [aura-misura]»"},
		{"delete-opportunity-tool", `{"ID":"01opp"}`, ""},
		{"delete-opportunity-tool", `{"id":""}`, ""},
		{"delete-opportunity-tool", `{"id":"  "}`, ""},
		{"delete-opportunity-tool", `{"id":7}`, ""},
		{"delete-opportunity-tool", `{"id":{"x":"01opp"}}`, ""},
		{"delete-note-tool", `{}`, ""},
		{"delete-note-tool", `not json`, ""},
		{"update-opportunity-tool", `{"id":"01opp"}`, ""},
	}
	for _, c := range cases {
		if got := describe(t, byName[c.tool], c.args); got != c.want {
			t.Errorf("%s %s: card target %q, want %q", c.tool, c.args, got, c.want)
		}
	}

	// The gateway's line is 120 runes after NFKC, which spells "…" as three dots.
	for tool, args := range map[string]string{"delete-company-tool": `{"id":"01co"}`, "delete-opportunity-tool": `{"id":"01deal"}`} {
		got := describe(t, byName[tool], args)
		if n := len([]rune(norm.NFKC.String(got))); !strings.Contains(got, " «lungo") || !strings.HasSuffix(got, "…»") || n > 120 || n < 110 {
			t.Errorf("a long name fills the card's 120 runes and still closes: %q (%d runes)", got, n)
		}
	}
}

// Another server's tool named delete-*-tool is not read as a CRM record.
func TestOnlyTheCRMRecipeDescribesItsDeletes(t *testing.T) {
	byName := crmShowFixture(t, map[string]map[string]any{"01opp": {"name": "x"}}, bridgePolicy{})
	if got := describe(t, byName["delete-opportunity-tool"], `{"id":"01opp"}`); got != "" {
		t.Fatalf("an unmanaged server's delete described as %q, want nothing", got)
	}
}
