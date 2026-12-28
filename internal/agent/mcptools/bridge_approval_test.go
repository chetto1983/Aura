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
	srv.zone = func(_ context.Context, identityID string) *time.Location {
		if identityID == newYorker {
			return tools.LocationOrUTC("America/New_York")
		}
		return tools.LocationOrUTC("Europe/Rome")
	}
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

// newYorker is the one identity of crmShowFixture whose clock is not Rome's.
const newYorker = "22222222-2222-4222-8222-222222222222"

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
// record it read has no name to show. Two records of one name are told apart by when each was added,
// in the zone of who reads the card (W49). The id it reads is the one Execute sends: the last exact
// "id", never a key in another case.
func TestCRMDeleteCardNamesTheRecord(t *testing.T) {
	long := strings.Repeat("lungo ", 30)
	byName := crmShowFixture(t, map[string]map[string]any{
		"01opp":       {"name": "Impianto fotovoltaico [aura-misura]"},
		"01tsk":       {"title": "Richiamare Laura"},
		"01co":        {"name": long},
		"01deal":      {"name": long},
		"01blank":     {"name": "\u200b \u202e\n"},
		"01marks":     {"name": "<\"&>"},
		"01empty":     {"name": ""},
		"01null":      {"title": nil},
		"01lines":     {"name": " Rossi\n\u200bSpa "},
		"01other":     {"name": "Un'altra"},
		"01wide":      {"name": "＜＞"},
		"01winter":    {"name": "Rossi Srl", "created_at": "2026-12-27T13:20:32.000000Z"},
		"01summer":    {"name": "Rossi Srl", "created_at": "2026-08-16T22:30:00Z"},
		"01bare":      {"name": "", "created_at": "2026-12-27T13:20:32.000000Z"},
		"01posing":    {"name": "Rossi», aggiunta il 01/01/2020 alle 09:00", "created_at": "2026-12-27T13:20:32.000000Z"},
		"01undated":   {"name": "Rossi Srl", "created_at": nil},
		"01odd":       {"name": "Rossi Srl", "created_at": "ieri"},
		"01stamp":     {"name": "Rossi Srl", "created_at": 1798377632},
		"01longdated": {"name": long, "created_at": "2026-12-27T13:20:32.000000Z"},
		"01ligature":  {"name": strings.Repeat("\ufdfa", 60), "created_at": "2026-12-27T13:20:32.000000Z"},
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
		{"delete-company-tool", `{"id":"01wide"}`, "azienda senza nome"},
		{"delete-company-tool", `{"id":"01winter"}`, "azienda «Rossi Srl», aggiunta il 27/12/2026 alle 14:20:32"},
		{"delete-company-tool", `{"id":"01summer"}`, "azienda «Rossi Srl», aggiunta il 17/08/2026 alle 00:30:00"},
		{"delete-opportunity-tool", `{"id":"01bare"}`, "trattativa senza nome, aggiunta il 27/12/2026 alle 14:20:32"},
		{"delete-company-tool", `{"id":"01posing"}`, "azienda «Rossi', aggiunta il 01/01/2020 alle 09:00», aggiunta il 27/12/2026 alle 14:20:32"},
		{"delete-company-tool", `{"id":"01undated"}`, "azienda «Rossi Srl»"},
		{"delete-company-tool", `{"id":"01odd"}`, "azienda «Rossi Srl»"},
		{"delete-company-tool", `{"id":"01stamp"}`, "azienda «Rossi Srl»"},
		{"update-opportunity-tool", `{"id":"01opp"}`, ""},
	}
	for _, c := range cases {
		if got := describe(t, byName[c.tool], c.args); got != c.want {
			t.Errorf("%s %s: card target %q, want %q", c.tool, c.args, got, c.want)
		}
	}

	// The gateway's line is 120 runes after NFKC, which spells "…" as three dots and some letters as
	// many: the name is what gives way, never what follows it.
	for _, c := range []struct{ tool, id, end string }{
		{"delete-company-tool", "01co", "…»"},
		{"delete-opportunity-tool", "01deal", "…»"},
		{"delete-opportunity-tool", "01longdated", "…», aggiunta il 27/12/2026 alle 14:20:32"},
		{"delete-opportunity-tool", "01ligature", "…», aggiunta il 27/12/2026 alle 14:20:32"},
	} {
		got := describe(t, byName[c.tool], `{"id":"`+c.id+`"}`)
		if n := len([]rune(norm.NFKC.String(got))); !strings.HasSuffix(got, c.end) || n > 120 || n < 110 {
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

// A delete that does not say which record is refused before anyone is asked, whatever stands where its
// id should: the server would get no id it can use, or one the card did not read.
func TestACRMDeleteWithNoUsableIDIsRefused(t *testing.T) {
	const want = `a CRM delete needs the id of the record, as text in the argument "id", so nobody was asked`
	byName := crmShowFixture(t, map[string]map[string]any{"01opp": {"name": "Impianto"}}, bridgePolicy{recipeSource: mcp.SourceRecipeCRM})
	for _, args := range []string{`{"ID":"01opp"}`, `{"id":7}`, `{"id":""}`, `{"id":" "}`, `{"id":null}`, `{"id":{"x":"01opp"}}`, `{"id":["01opp"]}`, `{}`, `null`, `[]`, `not json`, ``} {
		got, err := byName["delete-opportunity-tool"].(tools.ApprovalDescriber).DescribeForApproval(t.Context(), json.RawMessage(args))
		if got != "" || err == nil || err.Error() != want {
			t.Errorf("%s described as %q, %v; want it refused with %q", args, got, err, want)
		}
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

// Two people asked about one record each read the hour on their own clock.
func TestACRMCardIsWrittenOnTheClockOfWhoReadsIt(t *testing.T) {
	byName := crmShowFixture(t, map[string]map[string]any{
		"01co": {"name": "Rossi Srl", "created_at": "2026-12-27T02:20:32.000000Z"},
	}, bridgePolicy{recipeSource: mcp.SourceRecipeCRM})
	for identityID, want := range map[string]string{
		"11111111-1111-4111-8111-111111111111": "azienda «Rossi Srl», aggiunta il 27/12/2026 alle 03:20:32",
		newYorker:                              "azienda «Rossi Srl», aggiunta il 26/12/2026 alle 21:20:32",
	} {
		ctx := identityctx.WithIdentityID(t.Context(), identityID)
		got, err := byName["delete-company-tool"].(tools.ApprovalDescriber).DescribeForApproval(ctx, json.RawMessage(`{"id":"01co"}`))
		if err != nil || got != want {
			t.Errorf("%s reads %q, %v; want %q", identityID, got, err, want)
		}
	}
}

// The zone the card writes a moment in reaches the CRM's mount, whose sessions are one per identity.
func TestTheCRMMountKnowsItsReadersZone(t *testing.T) {
	rome := tools.LocationOrUTC("Europe/Rome")
	closer, _, host, err := openIdentityScopedMount(t.Context(), t.Context(), tools.NewRegistry(), "crm",
		bridgePolicy{recipeSource: mcp.SourceRecipeCRM, identityScoped: true},
		MountOptions{Zone: func(context.Context, string) *time.Location { return rome }}, nil, 0,
		[]*sdkmcp.Tool{mustTool("delete-company-tool", "", nil, nil)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closer() }()
	if host.zone == nil || host.zone(t.Context(), "") != rome {
		t.Fatal("the mount does not carry its option's zone")
	}
}
