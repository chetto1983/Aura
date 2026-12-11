package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// recipePolicy is the policy the bridge gives a mount of the shipped recipe `name`, as production
// derives it: a hand-built policy once carried a field production never set for `mail`.
func recipePolicy(t *testing.T, name string) bridgePolicy {
	t.Helper()
	entry, ok := mcpmanager.LookupCatalog(name)
	if !ok {
		t.Fatalf("%s recipe missing", name)
	}
	return managedBridgePolicy(entry.Server)
}

// crmMount serves the pinned Relaticle tool list from an echoing fixture, bridged with policy.
func crmMount(t *testing.T, policy bridgePolicy) *MountedServer {
	t.Helper()
	pinned := pinnedCRMTools(t)
	srv, _ := newInMemoryMounted(t, pinned...)
	srv.trackBridgedTools(bridgeToolsWithPolicy("crm", srv, pinned, time.Second, policy))
	return srv
}

// Every tool the table routes to is one the pinned image serves.
func TestCRMTableNamesOnlyServedTools(t *testing.T) {
	served := map[string]bool{}
	for _, name := range toolNames(pinnedCRMTools(t)) {
		served[name] = true
	}
	for entityName, e := range crmEntities {
		for _, name := range []string{e.List, e.Show, e.Create, e.Update, e.Delete} {
			if !served[name] {
				t.Errorf("%s: %s is not in the pinned tool list", entityName, name)
			}
		}
	}
	for _, name := range append([]string{crmSchemaTool, crmAggregateTool, crmActivityTool}, slices.Collect(maps.Values(crmWorkspaceTools))...) {
		if !served[name] {
			t.Errorf("%s is not in the pinned tool list", name)
		}
	}
}

// The cockpit reaches exactly the table's tool for an entity and a verb, with the route's own
// arguments; anything else never leaves Aura.
func TestCRMRoutesReachOnlyTheirTool(t *testing.T) {
	srv := crmMount(t, recipePolicy(t, mcpmanager.CRMServerName))
	caller := NewCRMCaller(func() *MountedServer { return srv })
	ctx := context.Background()

	for _, c := range []struct {
		entity, verb string
		args         map[string]any
		wantTool     string
		wantArgs     map[string]any
	}{
		{"people", mcp.CRMList, map[string]any{"page": 2}, "list-people-tool", map[string]any{"page": float64(2)}},
		{"tasks", mcp.CRMList, map[string]any{"q": "Laura"}, "list-tasks-tool",
			map[string]any{"filter": map[string]any{"title": map[string]any{"$contains": "Laura"}}}},
		{"people", mcp.CRMList, map[string]any{"q": "Laura", "filter": map[string]any{"job_title": map[string]any{"$eq": "CEO"}}},
			"list-people-tool", map[string]any{"filter": map[string]any{"$and": []any{
				map[string]any{"job_title": map[string]any{"$eq": "CEO"}},
				map[string]any{"name": map[string]any{"$contains": "Laura"}},
			}}}},
		{"companies", mcp.CRMShow, map[string]any{"id": "01co", "q": "x"}, "get-company-tool", map[string]any{"id": "01co"}},
		{"companies", mcp.CRMShow, map[string]any{"id": "01co"}, "get-company-tool", map[string]any{"id": "01co"}},
		{"notes", mcp.CRMSchema, nil, crmSchemaTool, map[string]any{"entity_type": "note"}},
		{"people", mcp.CRMSchema, map[string]any{"entity_type": "company"}, crmSchemaTool, map[string]any{"entity_type": "people"}},
		{"opportunities", mcp.CRMPipeline, map[string]any{"group_by": "company"}, crmAggregateTool, map[string]any{"group_by": "stage"}},
		{"companies", mcp.CRMHistory, map[string]any{"record_id": "01co", "page": 2, "record_type": "people", "days": 1},
			crmActivityTool, map[string]any{"record_id": "01co", "page": float64(2), "record_type": "company", "days": float64(30)}},
		{"notes", mcp.CRMHistory, map[string]any{"record_id": "01no"},
			crmActivityTool, map[string]any{"record_id": "01no", "record_type": "note", "days": float64(30)}},
		{"people", mcp.CRMCreate, map[string]any{"name": json.RawMessage(`"Laura"`), "company_id": "01co"},
			"create-people-tool", map[string]any{"company_id": "01co", "name": "Laura"}},
		{"companies", mcp.CRMUpdate, map[string]any{"id": "01co", "account_owner_id": nil,
			"custom_fields": json.RawMessage(`{"icp":true}`)},
			"update-company-tool", map[string]any{"account_owner_id": nil, "custom_fields": map[string]any{"icp": true}, "id": "01co"}},
		{"opportunities", mcp.CRMUpdate, map[string]any{"id": "01op", "custom_fields": json.RawMessage(`{"stage":"01st"}`)},
			"update-opportunity-tool", map[string]any{"custom_fields": map[string]any{"stage": "01st"}, "id": "01op"}},
		{"opportunities", mcp.CRMCreate, map[string]any{"name": "Rinnovo", "company_id": "01co", "contact_id": "01pe"},
			"create-opportunity-tool", map[string]any{"name": "Rinnovo", "company_id": "01co", "contact_id": "01pe"}},
		{"notes", mcp.CRMCreate, map[string]any{"title": "Chiamata", "people_ids": []string{"01pe"},
			"custom_fields": json.RawMessage(`{"body":"Richiamare"}`)},
			"create-note-tool", map[string]any{"title": "Chiamata", "people_ids": []any{"01pe"}, "custom_fields": map[string]any{"body": "Richiamare"}}},
		{"notes", mcp.CRMUpdate, map[string]any{"id": "01no", "title": "Chiamata fatta"},
			"update-note-tool", map[string]any{"id": "01no", "title": "Chiamata fatta"}},
		{"tasks", mcp.CRMCreate, map[string]any{"title": "Richiamare", "opportunity_ids": json.RawMessage(`["01op"]`),
			"company_ids": []string{}, "custom_fields": json.RawMessage(`{"status":"01st"}`)},
			"create-task-tool", map[string]any{"title": "Richiamare", "opportunity_ids": []any{"01op"}, "company_ids": []any{},
				"custom_fields": map[string]any{"status": "01st"}}},
		{"tasks", mcp.CRMUpdate, map[string]any{"id": "01ta", "custom_fields": json.RawMessage(`{"status":"01done"}`)},
			"update-task-tool", map[string]any{"id": "01ta", "custom_fields": map[string]any{"status": "01done"}}},
		{"companies", mcp.CRMDelete, map[string]any{"id": "01co"}, "delete-company-tool", map[string]any{"id": "01co"}},
		{"people", mcp.CRMDelete, map[string]any{"id": "01pe"}, "delete-people-tool", map[string]any{"id": "01pe"}},
		{"opportunities", mcp.CRMDelete, map[string]any{"id": "01op"}, "delete-opportunity-tool", map[string]any{"id": "01op"}},
		{"notes", mcp.CRMDelete, map[string]any{"id": "01no"}, "delete-note-tool", map[string]any{"id": "01no"}},
		{"tasks", mcp.CRMDelete, map[string]any{"id": "01ta"}, "delete-task-tool", map[string]any{"id": "01ta"}},
		{"", mcp.CRMSearch, map[string]any{"query": "Ferraris", "limit": 5}, "search", map[string]any{"query": "Ferraris", "limit": float64(5)}},
		{"", mcp.CRMAccount, nil, "who-ami-tool", map[string]any{}},
		{"", mcp.CRMSummary, nil, "get-crm-summary-tool", map[string]any{}},
		{"", mcp.CRMUploadURL, map[string]any{"filename": "a.pdf"}, "create-upload-url", map[string]any{"filename": "a.pdf"}},
		{"", mcp.CRMUploadFile, map[string]any{"upload_id": "u", "filename": "a.pdf"}, "upload-file", map[string]any{"upload_id": "u", "filename": "a.pdf"}},
		{"tasks", mcp.CRMCreate, map[string]any{"title": "Richiamare", "assignee_ids": []string{"01us"}},
			"create-task-tool", map[string]any{"title": "Richiamare", "assignee_ids": []any{"01us"}}},
	} {
		payload, err := caller.Call(ctx, c.entity, c.verb, c.args)
		if err != nil {
			t.Fatalf("%s %s: %v", c.entity, c.verb, err)
		}
		tool, raw, _ := strings.Cut(payload.Text, ":")
		var got map[string]any
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatalf("%s %s: echoed args %q: %v", c.entity, c.verb, raw, err)
		}
		if tool != c.wantTool || !jsonEqual(got, c.wantArgs) {
			t.Errorf("%s %s reached %s %v, want %s %v", c.entity, c.verb, tool, got, c.wantTool, c.wantArgs)
		}
	}

	for _, c := range []struct{ entity, verb string }{
		{"people", "send-email-tool"}, {"people", "destroy"}, {"../people", mcp.CRMList}, {"users", mcp.CRMList},
		{"companies", mcp.CRMPipeline}, {"", ""}, {"notes", mcp.CRMPipeline}, {"people", mcp.CRMSearch},
		{"people", mcp.CRMAccount}, {"opportunities", mcp.CRMSummary},
	} {
		if _, err := caller.Call(ctx, c.entity, c.verb, nil); !errors.Is(err, mcp.ErrCRMNoRoute) {
			t.Errorf("%q %q = %v, want ErrCRMNoRoute", c.entity, c.verb, err)
		}
	}
}

// A write carries only the fields its entity takes, each of its declared kind; nothing reaches the
// CRM otherwise.
func TestCRMWritesCarryOnlyTheirFields(t *testing.T) {
	srv := crmMount(t, recipePolicy(t, mcpmanager.CRMServerName))
	caller := NewCRMCaller(func() *MountedServer { return srv })
	for name, c := range map[string]struct {
		entity, verb string
		args         map[string]any
	}{
		"another entity's field": {"people", mcp.CRMCreate, map[string]any{"name": "x", "account_owner_id": "01u"}},
		"a tool's own argument":  {"companies", mcp.CRMUpdate, map[string]any{"id": "01co", "include": []string{"people"}}},
		"an id on a create":      {"people", mcp.CRMCreate, map[string]any{"id": "01pe", "name": "x"}},
		"a search on a write":    {"people", mcp.CRMCreate, map[string]any{"q": "x"}},
		"a name that is a list":  {"people", mcp.CRMCreate, map[string]any{"name": []string{"x"}}},
		"a null name":            {"companies", mcp.CRMUpdate, map[string]any{"id": "01co", "name": nil}},
		"fields that are a list": {"people", mcp.CRMUpdate, map[string]any{"id": "01pe", "custom_fields": json.RawMessage(`[]`)}},
		"a number for an id":     {"people", mcp.CRMUpdate, map[string]any{"id": 7}},
		"a null company":         {"people", mcp.CRMUpdate, map[string]any{"id": "01pe", "company_id": nil}},
		"broken raw json":        {"people", mcp.CRMCreate, map[string]any{"name": json.RawMessage(`"x`)}},
		"a deal's account owner": {"opportunities", mcp.CRMUpdate, map[string]any{"id": "01op", "account_owner_id": "01u"}},
		"assignees as one id":    {"tasks", mcp.CRMCreate, map[string]any{"title": "x", "assignee_ids": "01u"}},
		"a note's assignees":     {"notes", mcp.CRMCreate, map[string]any{"title": "x", "assignee_ids": []string{"01u"}}},
		"a link that is one id":  {"notes", mcp.CRMCreate, map[string]any{"title": "x", "people_ids": "01pe"}},
		"a link list of numbers": {"tasks", mcp.CRMCreate, map[string]any{"title": "x", "people_ids": []any{"01pe", 7}}},
		"a null link list":       {"notes", mcp.CRMCreate, map[string]any{"title": "x", "company_ids": nil}},
		"a note's name":          {"notes", mcp.CRMCreate, map[string]any{"name": "x"}},
		"a list for a title":     {"tasks", mcp.CRMUpdate, map[string]any{"id": "01ta", "title": []string{"x"}}},
		"a field on a delete":    {"people", mcp.CRMDelete, map[string]any{"id": "01pe", "name": "x"}},
		"a number id on delete":  {"companies", mcp.CRMDelete, map[string]any{"id": 7}},
	} {
		if _, err := caller.Call(context.Background(), c.entity, c.verb, c.args); !errors.Is(err, mcp.ErrCRMBadArgument) {
			t.Errorf("%s: %v, want ErrCRMBadArgument", name, err)
		}
	}
}

// No mount, or a mount that is not the shipped recipe, is "not installed", never a call.
func TestCRMCallerNeedsTheCRMRecipe(t *testing.T) {
	other := crmMount(t, bridgePolicy{})
	for name, host := range map[string]func() *MountedServer{
		"no resolver":       nil,
		"not mounted":       func() *MountedServer { return nil },
		"another server":    func() *MountedServer { return other },
		"no tools to judge": func() *MountedServer { return &MountedServer{} },
	} {
		_, err := NewCRMCaller(host).Call(context.Background(), "people", mcp.CRMList, nil)
		if !errors.Is(err, mcp.ErrCRMUnavailable) {
			t.Errorf("%s: %v, want ErrCRMUnavailable", name, err)
		}
	}
}

func jsonEqual(a, b map[string]any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}
