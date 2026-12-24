package agui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

func TestConnectorState(t *testing.T) {
	running, stopped, starting := usersandbox.BoxRunning, usersandbox.BoxStopped, usersandbox.BoxStarting
	for name, tc := range map[string]struct {
		facts connectorFacts
		want  string
	}{
		"off":                        {connectorFacts{off: true}, "off"},
		"off before account":         {connectorFacts{off: true, needsAccount: true, failed: true}, "off"},
		"account absent":             {connectorFacts{needsAccount: true}, "sign_in"},
		"account before box":         {connectorFacts{needsAccount: true, inBox: true, box: stopped}, "sign_in"},
		"account unreadable":         {connectorFacts{failed: true}, "error"},
		"docker does not answer":     {connectorFacts{inBox: true, failed: true}, "error"},
		"box stopped":                {connectorFacts{inBox: true, box: stopped}, "asleep"},
		"box starting":               {connectorFacts{inBox: true, box: starting}, "starting"},
		"answered":                   {connectorFacts{answered: true}, "ready"},
		"answered, account linked":   {connectorFacts{answered: true, linked: true}, "connected"},
		"answered in a box":          {connectorFacts{inBox: true, box: running, answered: true}, "ready"},
		"box server past deadline":   {connectorFacts{inBox: true, box: running, late: true}, "starting"},
		"other server past deadline": {connectorFacts{late: true}, "error"},
		"no answer":                  {connectorFacts{}, "error"},
		"no answer, linked":          {connectorFacts{linked: true}, "error"},
	} {
		if got := connectorState(tc.facts); got != tc.want {
			t.Errorf("%s: connectorState = %q, want %q", name, got, tc.want)
		}
	}
}

func boxDoc(source string) mcp.ManagedConfig {
	return mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"sheets": {Command: "x", Source: source, Runtime: mcp.ManagedRuntime{Kind: mcp.RuntimeKindBox}},
	}}
}

func lookAt(t *testing.T, s *Server, name string) (state string, ok bool, errText string) {
	t.Helper()
	rec := doGov(t, s, http.MethodGet, "/api/governance/mcp/"+name+"/probe")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var body struct {
		State string `json:"state"`
		OK    bool   `json:"ok"`
		Name  string `json:"name"`
		Err   string `json:"err"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Name != name {
		t.Errorf("name = %q, want %q", body.Name, name)
	}
	return body.State, body.OK, body.Err
}

func TestProbeOfABoxServer(t *testing.T) {
	for name, tc := range map[string]struct {
		states []usersandbox.BoxState
		boxErr error
		answer bool
		want   string
		dials  int
	}{
		"stopped box":               {states: []usersandbox.BoxState{usersandbox.BoxStopped}, want: "asleep"},
		"starting box":              {states: []usersandbox.BoxState{usersandbox.BoxStarting}, want: "starting"},
		"docker error":              {boxErr: errors.New("daemon gone"), want: "error"},
		"running box":               {states: []usersandbox.BoxState{usersandbox.BoxRunning}, answer: true, want: "ready", dials: 1},
		"broken in a running box":   {states: []usersandbox.BoxState{usersandbox.BoxRunning}, want: "error", dials: 1},
		"box stops during the look": {states: []usersandbox.BoxState{usersandbox.BoxRunning, usersandbox.BoxStopped}, want: "asleep", dials: 1},
	} {
		t.Run(name, func(t *testing.T) {
			board := &scriptedMCPBoard{doc: boxDoc("recipe:gridcraft"), inBox: true, boxStates: tc.states, boxErr: tc.boxErr}
			board.probe = func(_ context.Context, name string, _ mcp.ManagedServer) mcp.ProbeResult {
				return mcp.ProbeResult{Name: name, OK: tc.answer, Detail: "x"}
			}
			state, ok, errText := lookAt(t, govServer(GovernanceProviders{MCP: board}), "sheets")
			if state != tc.want || ok != tc.answer || len(board.probed) != tc.dials {
				t.Errorf("state %q, ok %v, dials %v; want %q, %v, %d", state, ok, board.probed, tc.want, tc.answer, tc.dials)
			}
			if tc.boxErr != nil && !strings.Contains(errText, "daemon gone") {
				t.Errorf("err = %q, want the reason", errText)
			}
		})
	}
}

// A server that hangs past the probe's own deadline: still starting in a box, broken elsewhere.
func TestProbePastTheDeadline(t *testing.T) {
	for _, tc := range []struct {
		inBox bool
		want  string
	}{{true, "starting"}, {false, "error"}} {
		board := &scriptedMCPBoard{doc: boxDoc("recipe:gridcraft"), inBox: tc.inBox,
			boxStates: []usersandbox.BoxState{usersandbox.BoxRunning}}
		board.probe = func(ctx context.Context, name string, _ mcp.ManagedServer) mcp.ProbeResult {
			<-ctx.Done()
			return mcp.ProbeResult{Name: name, Detail: "dial failed", Err: ctx.Err().Error()}
		}
		if state, _, _ := lookAt(t, govServer(GovernanceProviders{MCP: board}), "sheets"); state != tc.want {
			t.Errorf("inBox %v: state = %q, want %q", tc.inBox, state, tc.want)
		}
	}
}

func TestProbeOfASwitchedOffServerDialsNothing(t *testing.T) {
	doc := boxDoc("recipe:gridcraft")
	server := doc.MCPServers["sheets"]
	server.Enabled = new(false)
	doc.MCPServers["sheets"] = server
	board := &scriptedMCPBoard{doc: doc, inBox: true}
	state, _, _ := lookAt(t, govServer(GovernanceProviders{MCP: board}), "sheets")
	if state != "off" || len(board.probed) != 0 || board.boxAsked != 0 {
		t.Errorf("state %q, dials %v, box asked %d; want off and nothing asked", state, board.probed, board.boxAsked)
	}
}

type scriptedAccounts struct {
	MCPAuthorizationProvider
	state MCPAuthorization
	err   error
}

func (a scriptedAccounts) AuthorizationState(context.Context, string) (MCPAuthorization, error) {
	return a.state, a.err
}

func TestProbeAsksForTheAccountBeforeAnyDial(t *testing.T) {
	remote := func(env ...string) mcp.ManagedConfig {
		return mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
			"linear": {Type: mcp.ServerTypeStreamableHTTP, URL: "https://x.invalid/mcp", Env: env},
		}}
	}
	for name, tc := range map[string]struct {
		doc   mcp.ManagedConfig
		auth  MCPAuthorization
		err   error
		want  string
		dials int
	}{
		"unlinked":        {doc: remote(), auth: MCPAuthorization{Supported: true}, want: "sign_in"},
		"expired":         {doc: remote(), auth: MCPAuthorization{Supported: true, Expired: true}, want: "sign_in"},
		"linked":          {doc: remote(), auth: MCPAuthorization{Supported: true, Authorized: true}, want: "connected", dials: 1},
		"takes none":      {doc: remote(), want: "ready", dials: 1},
		"has its own key": {doc: remote("MCP_HEADER_X-API-Key=k"), auth: MCPAuthorization{Supported: true}, want: "ready", dials: 1},
		"unreadable":      {doc: remote(), err: errors.New("grant store down"), want: "error"},
	} {
		t.Run(name, func(t *testing.T) {
			board := &scriptedMCPBoard{doc: tc.doc}
			s := govServer(GovernanceProviders{MCP: board})
			s.SetMCPAuthorizations(scriptedAccounts{state: tc.auth, err: tc.err})
			state, _, _ := lookAt(t, s, "linear")
			if state != tc.want || len(board.probed) != tc.dials {
				t.Errorf("state %q, dials %v; want %q, %d", state, board.probed, tc.want, tc.dials)
			}
		})
	}
}

// WhatsApp's account is a paired phone, which the bridge knows.
func TestProbeReadsWhatsAppsAccountFromTheBridge(t *testing.T) {
	doc := mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"whatsapp": {Type: mcp.ServerTypeStreamableHTTP, URL: "http://whatsapp:8080/mcp/", Source: "recipe:whatsapp"},
	}}
	for name, tc := range map[string]struct {
		code  int
		body  string
		want  string
		dials int
	}{
		"no phone":     {200, `{"paired":false}`, "sign_in", 0},
		"paired":       {200, `{"paired":true,"jid":"393331112222:3@s.whatsapp.net"}`, "connected", 1},
		"bridge broke": {502, `{}`, "error", 0},
	} {
		t.Run(name, func(t *testing.T) {
			bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Tenant-ID") != govOperator {
					t.Errorf("tenant = %q, want the caller", r.Header.Get("X-Tenant-ID"))
				}
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer bridge.Close()
			board := &scriptedMCPBoard{doc: doc}
			s := govServer(GovernanceProviders{MCP: board})
			s.SetWhatsAppBridge(bridge.URL, "secret")
			state, _, _ := lookAt(t, s, "whatsapp")
			if state != tc.want || len(board.probed) != tc.dials {
				t.Errorf("state %q, dials %v; want %q, %d", state, board.probed, tc.want, tc.dials)
			}
		})
	}
}

func TestListCarriesEachConnectorsWords(t *testing.T) {
	doc := mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"posta":  {Source: mcp.SourceRecipeMail, Env: []string{"API_KEY=sk-topsecret"}},
		"linear": {Command: "l"},
		"silent": {Command: "s"},
	}}
	board := &scriptedMCPBoard{doc: doc, titles: map[string]string{"linear": "Linear", "posta": "Gofer"}}
	rec := doGov(t, govServer(GovernanceProviders{MCP: board}), http.MethodGet, "/api/governance/mcp")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "sk-topsecret") {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	var body struct {
		Servers []struct {
			Name, Icon   string
			Title, About struct{ IT, EN string }
		} `json:"servers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	got := map[string][3]string{}
	for _, s := range body.Servers {
		got[s.Name] = [3]string{s.Title.IT, s.Title.EN, s.Icon}
	}
	want := map[string][3]string{
		"posta":  {"Posta, calendario e contatti", "Mail, calendar and contacts", "mail"},
		"linear": {"Linear", "Linear", ""},
		"silent": {"", "", ""},
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s = %q, want %q", name, got[name], w)
		}
	}
}
