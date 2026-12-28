package mcptools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/text/unicode/norm"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/mcp"
)

// crmShowFixture answers Relaticle's show tools as the pinned image does, from records by id; an
// unknown id answers isError, as BaseShowTool's "not found" does. "01slow" answers nothing before the
// call is given up and "01html" a page that is not JSON. No test here has a delete that may reach the
// server.
func crmShowFixture(t *testing.T, records map[string]map[string]any, policy bridgePolicy) map[string]tools.Tool {
	t.Helper()
	srv, server := newInMemoryMounted(t)
	show := func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		var args struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(req.Params.Arguments, &args)
		switch args.ID {
		case "01slow":
			<-ctx.Done()
			return nil, ctx.Err()
		case "01html":
			return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "<h1>not found</h1>"}}}, nil
		}
		attrs, ok := records[args.ID]
		if !ok {
			return &sdkmcp.CallToolResult{IsError: true, Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "not found"}}}, nil
		}
		body, _ := json.Marshal(map[string]any{"data": map[string]any{"id": args.ID, "attributes": attrs}})
		return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: string(body)}}}, nil
	}
	remove := func(_ context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		t.Errorf("the server was asked to run %s %s", req.Params.Name, req.Params.Arguments)
		return &sdkmcp.CallToolResult{}, nil
	}
	var advertised []*sdkmcp.Tool
	for _, entity := range crmEntities {
		server.AddTool(mustTool(entity.Show, "", nil, nil), show)
		server.AddTool(mustTool(entity.Delete, "", nil, nil), remove)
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

// A CRM delete's card says which record goes, by its name and never by its id, and says so when the
// record it read has no name to show. The id it reads is the one Execute sends: the last exact "id", never a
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
		"01empty": {"name": ""},
		"01null":  {"title": nil},
		"01lines": {"name": " Rossi\n\u200bSpa "},
		"01other": {"name": "Un'altra"},
	}, bridgePolicy{recipeSource: mcp.SourceRecipeCRM})

	cases := []struct{ tool, args, want string }{
		{"delete-opportunity-tool", `{"id":"01opp"}`, "trattativa «Impianto fotovoltaico [aura-misura]»"},
		{"delete-task-tool", `{"id":"01tsk"}`, "attività «Richiamare Laura»"},
		{"delete-opportunity-tool", `{"id":"01empty"}`, "trattativa senza nome"},
		{"delete-task-tool", `{"id":"01null"}`, "attività senza nome"},
		{"delete-company-tool", `{"id":"01blank"}`, "azienda senza nome"},
		{"delete-company-tool", `{"id":"01marks"}`, "azienda senza nome"},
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

// Nobody is asked to delete a record the card cannot name: the call is refused with Aura's own words,
// the get tool the model can check with, and nothing the CRM answered.
func TestACRMDeleteNobodyCouldReadIsRefused(t *testing.T) {
	const want = "the record to delete could not be read from the CRM, so nobody was asked. " +
		"Check that it exists with crm__get-opportunity-tool and try again"
	for name, id := range map[string]string{
		"isError": "01gone", "not JSON": "01html", "slower than the limit": "01slow",
		"no name attribute": "01other", "a name that is not text": "01num",
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				byName := crmShowFixture(t, map[string]map[string]any{
					"01other": {"title": "Un'altra"}, "01num": {"name": 7},
				}, bridgePolicy{recipeSource: mcp.SourceRecipeCRM})
				started := time.Now()
				got, err := byName["delete-opportunity-tool"].(tools.ApprovalDescriber).DescribeForApproval(t.Context(), json.RawMessage(`{"id":"`+id+`"}`))
				if got != "" || err == nil || err.Error() != want {
					t.Fatalf("described as %q, %v; want it refused with %q", got, err, want)
				}
				if waited := time.Since(started); id == "01slow" && waited != crmDescribeTimeout {
					t.Fatalf("the card waited %v for the CRM, want %v", waited, crmDescribeTimeout)
				}
			})
		})
	}
}

// The refusal through the agent's own loop: no card, no delete at the server (crmShowFixture fails the
// test on one), and the model reads why.
func TestTheModelReadsWhyAnUnreadableCRMDeleteIsRefused(t *testing.T) {
	byName := crmShowFixture(t, nil, bridgePolicy{recipeSource: mcp.SourceRecipeCRM})
	remove := byName["delete-opportunity-tool"].(*bridgedTool)
	spec := remove.Spec()
	spec.Deferred = false
	remove.storeSpec(spec)
	registry := tools.NewRegistry()
	registry.Register(tools.TextResponse{})
	registry.Register(remove)
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("D", spec.Name, `{"id":"01gone"}`)),
		agenttest.TextChunks("stop", "done"),
	)
	budget, err := agent.NewBudget(agent.BudgetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	loop := agent.NewLlmAgent(agent.LlmAgentConfig{
		Client: client, LLM: llm.Config{Model: "m", Provider: "test", TotalTimeoutSec: 30}, Registry: registry,
		PreviewCap: 2048, RunDir: t.TempDir(), SessionID: uuid.NewString(),
		UserTurns:     []llm.Message{{Role: llm.RoleUser, Content: "elimina la trattativa"}},
		Gateway:       gateway.New(config.ProfileSingleUserHardened, nil),
		ParkApprovals: true,
	})
	ctx := gateway.WithResponder(identityctx.WithIdentityID(t.Context(), "11111111-1111-4111-8111-111111111111"))
	for ev, err := range loop.Run(agent.InvocationContext{Ctx: ctx, RequestID: uuid.Must(uuid.NewV7()), Budget: budget}) {
		if err != nil {
			t.Fatal(err)
		}
		if ev.Actions.AwaitingInput != nil || ev.Actions.ParkedTurn != nil {
			t.Fatalf("the call was parked: %+v", ev.Actions)
		}
	}
	read := ""
	for _, message := range client.LastRequest().Messages {
		if message.ToolCallID == "D" {
			read = message.Content
		}
	}
	if !strings.Contains(read, "nobody was asked. Check that it exists with crm__get-opportunity-tool") || strings.Contains(read, "not found") {
		t.Fatalf("the model read %q, want the reason and nothing the CRM said", read)
	}
}
