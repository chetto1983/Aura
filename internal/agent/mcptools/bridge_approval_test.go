package mcptools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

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
	for _, target := range crmDeleteTargets {
		server.AddTool(mustTool(target.showTool, "", nil, nil), show)
	}
	for name := range crmDeleteTargets {
		advertised = append(advertised, mustTool(name, "", nil, nil))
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

// A CRM delete's card says which record goes, not only that an "id" was passed.
func TestCRMDeleteCardNamesTheRecord(t *testing.T) {
	long := strings.Repeat("lungo ", 30)
	byName := crmShowFixture(t, map[string]map[string]any{
		"01opp": {"name": "Impianto fotovoltaico [aura-misura]"},
		"01tsk": {"title": "Richiamare Laura"},
		"01co":  {"name": long},
	}, bridgePolicy{recipeSource: mcp.SourceRecipeCRM})

	cases := []struct{ tool, args, want string }{
		{"delete-opportunity-tool", `{"id":"01opp"}`, "trattativa «Impianto fotovoltaico [aura-misura]» · 01opp"},
		{"delete-task-tool", `{"id":"01tsk"}`, "attività «Richiamare Laura» · 01tsk"},
		{"delete-people-tool", `{"id":"01gone"}`, "persona · 01gone"},
		{"delete-note-tool", `{}`, ""},
		{"delete-note-tool", `not json`, ""},
		{"update-opportunity-tool", `{"id":"01opp"}`, ""},
	}
	for _, c := range cases {
		if got := describe(t, byName[c.tool], c.args); got != c.want {
			t.Errorf("%s %s: card target %q, want %q", c.tool, c.args, got, c.want)
		}
	}

	got := describe(t, byName["delete-company-tool"], `{"id":"01co"}`)
	if !strings.HasPrefix(got, "azienda «lungo") || !strings.HasSuffix(got, "…» · 01co") || len([]rune(got)) > 120 {
		t.Fatalf("a long name is cut so the id still fits the card's 120 runes: %q (%d runes)", got, len([]rune(got)))
	}
}

// Another server's tool named delete-*-tool is not read as a CRM record.
func TestOnlyTheCRMRecipeDescribesItsDeletes(t *testing.T) {
	byName := crmShowFixture(t, map[string]map[string]any{"01opp": {"name": "x"}}, bridgePolicy{})
	if got := describe(t, byName["delete-opportunity-tool"], `{"id":"01opp"}`); got != "" {
		t.Fatalf("an unmanaged server's delete described as %q, want nothing", got)
	}
}
