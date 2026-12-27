package agui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

const (
	toolsPerson = "00000000-0000-0000-0000-0000000000c3"
	toolsOther  = "00000000-0000-0000-0000-0000000000d4"
)

// untouchedBoard fails the test for any question that could open a session or look at a box.
func untouchedBoard(t *testing.T, names ...string) *scriptedMCPBoard {
	t.Helper()
	servers := map[string]mcp.ManagedServer{}
	for _, name := range names {
		servers[name] = mcp.ManagedServer{Command: "x"}
	}
	board := &scriptedMCPBoard{doc: mcp.ManagedConfig{MCPServers: servers}, inBox: true}
	t.Cleanup(func() {
		if len(board.probed) != 0 || board.boxAsked != 0 {
			t.Errorf("dialled %v and asked the box %d times, want neither", board.probed, board.boxAsked)
		}
	})
	return board
}

// silentLedger is a ledger nothing may write to.
type silentLedger struct{ t *testing.T }

func (l silentLedger) Insert(context.Context, toolinvocations.Event) error {
	l.t.Error("a decision fact was written")
	return nil
}

func (l silentLedger) Reserve(context.Context, toolinvocations.Event) (bool, *toolinvocations.Event, error) {
	l.t.Error("a call was reserved")
	return true, nil, nil
}

func (l silentLedger) GetEnd(context.Context, string, string, string) (*toolinvocations.Event, error) {
	return nil, nil
}

// personalRules are the policies and the "always" answers of each identity, by tool.
type personalRules struct {
	t        *testing.T
	policies map[string]map[string]gateway.Policy
	always   map[string]map[string]bool
	err      error
}

func (r personalRules) Get(_ context.Context, identityID, tool, _ string) (gateway.Policy, bool, error) {
	policy, ok := r.policies[identityID][tool]
	return policy, ok, r.err
}

func (r personalRules) Has(_ context.Context, identityID, tool, _ string) (bool, error) {
	return r.always[identityID][tool], r.err
}

func (r personalRules) Grant(context.Context, string, string, string, string, string) error {
	r.t.Error("a grant was written")
	return nil
}

func toolsServer(t *testing.T, board *scriptedMCPBoard, rules personalRules, registered ...tools.Tool) *Server {
	t.Helper()
	rules.t = t
	gw := gateway.New(config.ProfileSingleUserHardened, silentLedger{t})
	gw.SetPolicyStore(rules)
	gw.SetGrantStore(rules)
	s := govServer(GovernanceProviders{MCP: board})
	s.SetPolicyTools(registeredTools(registered))
	s.SetToolStanding(gw)
	return s
}

func askTools(s *Server, identity, target string) *httptest.ResponseRecorder {
	req := withPrincipal(httptest.NewRequest(http.MethodGet, target, nil), identity)
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req)
	return rec
}

func readTools(t *testing.T, rec *httptest.ResponseRecorder) []connectorTool {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var body struct {
		Tools []connectorTool `json:"tools"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Tools
}

func mailTools() []tools.Tool {
	return []tools.Tool{
		specTool{Name: "mail__send_message", MCPServer: "mail", TrustedRecipeTool: "send_message", Title: "Send a message", Mutating: true, Destructive: true},
		specTool{Name: "mail__list_events", MCPServer: "mail", TrustedRecipeTool: "list_events", Title: "Appointments"},
		specTool{Name: "mail__delete_message", MCPServer: "mail", TrustedRecipeTool: "delete_message", Title: "Delete a message", Mutating: true, Destructive: true},
		specTool{Name: "mail__a_long_name_cut_1f2e3d", MCPServer: "mail", TrustedRecipeTool: "a_long_name_cut_and_hashed", Mutating: true},
		specTool{Name: "mail__bare", MCPServer: "mail"},
		specTool{Name: "mail2__read", MCPServer: "mail2", TrustedRecipeTool: "read"},
		specTool{Name: "shell_exec", Mutating: true},
	}
}

func TestConnectorToolsAnswerForTheSignedInPerson(t *testing.T) {
	rules := personalRules{
		policies: map[string]map[string]gateway.Policy{
			toolsPerson:     {"mail__list_events": gateway.PolicyAsk},
			toolsOther:      {"mail__list_events": gateway.PolicyDeny},
			localIdentityID: {"mail__bare": gateway.PolicyDeny},
		},
		always: map[string]map[string]bool{
			toolsPerson:     {"mail__delete_message": true},
			localIdentityID: {"mail__send_message": true},
		},
	}
	s := toolsServer(t, untouchedBoard(t, "mail", "mail2"), rules, mailTools()...)

	expected := func(appointments, deletes gateway.Standing) []connectorTool {
		return []connectorTool{
			{Tool: "mail__a_long_name_cut_1f2e3d", Name: "a_long_name_cut_and_hashed", Answer: gateway.StandingRuns},
			{Tool: "mail__bare", Name: "mail__bare", Answer: gateway.StandingRuns},
			{Tool: "mail__list_events", Name: "list_events", Title: "Appointments", Answer: appointments},
			{Tool: "mail__delete_message", Name: "delete_message", Title: "Delete a message", Answer: deletes},
			{Tool: "mail__send_message", Name: "send_message", Title: "Send a message", Answer: gateway.StandingAsks},
		}
	}
	for identity, want := range map[string][]connectorTool{
		toolsPerson: expected(gateway.StandingAsks, gateway.StandingRuns),
		toolsOther:  expected(gateway.StandingForbidden, gateway.StandingAsks),
	} {
		if got := readTools(t, askTools(s, identity, "/api/governance/mcp/mail/tools")); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: tools = %+v\nwant %+v", identity, got, want)
		}
	}
}

func TestConnectorToolsOfUnreadableRulesAsk(t *testing.T) {
	rules := personalRules{err: errors.New("database gone"),
		always: map[string]map[string]bool{toolsPerson: {"mail__send_message": true}}}
	s := toolsServer(t, untouchedBoard(t, "mail"), rules, mailTools()...)
	for _, tool := range readTools(t, askTools(s, toolsPerson, "/api/governance/mcp/mail/tools")) {
		if tool.Answer != gateway.StandingAsks {
			t.Errorf("%s = %q with rules that cannot be read, want %q", tool.Name, tool.Answer, gateway.StandingAsks)
		}
	}
}

func TestConnectorToolsBody(t *testing.T) {
	odd := `a/b "c" d`
	s := toolsServer(t, untouchedBoard(t, "mail", "sheets", odd), personalRules{},
		append(mailTools(), specTool{Name: "a_b__read", MCPServer: odd, TrustedRecipeTool: "read"})...)
	for target, want := range map[string]struct {
		code int
		body string
	}{
		"/api/governance/mcp/sheets/tools":                {200, `{"tools":[]}`},
		"/api/governance/mcp/a%2Fb%20%22c%22%20d/tools":   {200, `{"tools":[{"tool":"a_b__read","name":"read","title":"","answer":"runs"}]}`},
		"/api/governance/mcp/ghost/tools":                 {404, "mcp server not found"},
		"/api/governance/mcp/%6Dail%2F..%2Fsheets/tools":  {404, "mcp server not found"},
		"/api/governance/mcp/shell_exec/tools":            {404, "mcp server not found"},
		"/api/governance/mcp/mail2/tools":                 {404, "mcp server not found"},
		"/api/governance/mcp/mail/tools?identity=another": {200, `"answer"`},
	} {
		rec := askTools(s, toolsPerson, target)
		if body := strings.TrimSpace(rec.Body.String()); rec.Code != want.code || !strings.Contains(body, want.body) {
			t.Errorf("GET %s = %d %s, want %d %s", target, rec.Code, body, want.code, want.body)
		}
	}
}

func TestConnectorToolsWithAnEmptyRegistry(t *testing.T) {
	s := toolsServer(t, untouchedBoard(t, "mail"), personalRules{})
	if got := strings.TrimSpace(askTools(s, toolsPerson, "/api/governance/mcp/mail/tools").Body.String()); got != `{"tools":[]}` {
		t.Fatalf("body = %s, want an empty list", got)
	}
}

func TestConnectorToolsWithNoGateway(t *testing.T) {
	s := toolsServer(t, untouchedBoard(t, "mail"), personalRules{}, mailTools()...)
	var absent *gateway.Gateway
	s.SetToolStanding(absent)
	for _, tool := range readTools(t, askTools(s, toolsPerson, "/api/governance/mcp/mail/tools")) {
		if tool.Answer != gateway.StandingRuns {
			t.Errorf("%s = %q, want %q as on an open profile", tool.Name, tool.Answer, gateway.StandingRuns)
		}
	}
}

func TestConnectorToolsUnwired(t *testing.T) {
	complete := func() *Server { return toolsServer(t, untouchedBoard(t, "mail"), personalRules{}, mailTools()...) }
	for name, unwire := range map[string]func(*Server){
		"no board":    func(s *Server) { s.SetGovernanceProviders(GovernanceProviders{}) },
		"no registry": func(s *Server) { s.SetPolicyTools(nil) },
		"no gateway":  func(s *Server) { s.SetToolStanding(nil) },
	} {
		s := complete()
		unwire(s)
		if rec := askTools(s, toolsPerson, "/api/governance/mcp/mail/tools"); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status = %d, want 503", name, rec.Code)
		}
	}
}

// identityStanding answers by who asks, so that two people at once cannot share an answer.
type identityStanding struct{}

func (identityStanding) Standing(ctx context.Context, _ tools.Spec) gateway.Standing {
	if identityctx.IdentityID(ctx) == toolsPerson {
		return gateway.StandingRuns
	}
	return gateway.StandingForbidden
}

func (s identityStanding) Allow(ctx context.Context, spec tools.Spec) (gateway.Standing, error) {
	return s.Standing(ctx, spec), nil
}

func TestConnectorToolsOfTwoPeopleAtOnce(t *testing.T) {
	s := toolsServer(t, untouchedBoard(t, "mail"), personalRules{}, mailTools()...)
	s.SetToolStanding(identityStanding{})
	mux := s.Mux()
	var wg sync.WaitGroup
	for i := range 40 {
		identity, want := toolsPerson, `"answer":"runs"`
		if i%2 == 1 {
			identity, want = toolsOther, `"answer":"forbidden"`
		}
		wg.Go(func() {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodGet, "/api/governance/mcp/mail/tools", nil), identity))
			if n := strings.Count(rec.Body.String(), want); n != 5 {
				t.Errorf("%s: %d answers %s in %s, want 5", identity, n, want, rec.Body)
			}
		})
	}
	wg.Wait()
}
