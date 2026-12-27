package agui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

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
		"answered, not in Aura":      {connectorFacts{answered: true, absent: true}, "error"},
		"linked, not in Aura":        {connectorFacts{answered: true, linked: true, absent: true}, "error"},
		"answered, on its way in":    {connectorFacts{answered: true, absent: true, mounting: true}, "starting"},
		"linked, on its way in":      {connectorFacts{answered: true, linked: true, absent: true, mounting: true}, "starting"},
		"no answer, on its way in":   {connectorFacts{mounting: true}, "error"},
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

// Aura runs no server the active profile leaves out: the list and the look say it is off.
func TestServerLeftOutOfTheProfileReadsOff(t *testing.T) {
	board := &scriptedMCPBoard{doc: boxDoc("recipe:gridcraft"), inBox: true, leftOut: map[string]bool{"sheets": true},
		mounted: map[string]bool{"sheets": true}}
	s := govServer(GovernanceProviders{MCP: board})
	state, _, _ := lookAt(t, s, "sheets")
	if state != "off" || len(board.probed) != 0 || board.boxAsked != 0 {
		t.Errorf("state %q, dials %v, box asked %d; want off and nothing asked", state, board.probed, board.boxAsked)
	}
	rec := doGov(t, s, http.MethodGet, "/api/governance/mcp")
	if !strings.Contains(rec.Body.String(), `"startupState":"left_out"`) {
		t.Errorf("list = %s, want the row left out", rec.Body)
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

// Only the server knows whether it wants an account, so without a grant it is dialled, by the
// real probe.
func TestProbeOfARemoteServer(t *testing.T) {
	echo := sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server {
		return sdkmcp.NewServer(&sdkmcp.Implementation{Name: "open", Version: "1"}, nil)
	}, nil)
	challenge := func(w http.ResponseWriter) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="x"`)
		w.WriteHeader(http.StatusUnauthorized)
	}
	open := httptest.NewServer(echo)
	locked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { challenge(w) }))
	keyed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "k" {
			challenge(w)
			return
		}
		echo.ServeHTTP(w, r)
	}))
	down := httptest.NewServer(echo)
	down.Close()
	t.Cleanup(func() {
		// An answering server holds the session's stream open until its connection goes.
		for _, server := range []*httptest.Server{open, locked, keyed} {
			server.CloseClientConnections()
			server.Close()
		}
	})

	noGrant := MCPAuthorization{Supported: true}
	for name, tc := range map[string]struct {
		url   string
		env   []string
		auth  MCPAuthorization
		err   error
		want  string
		dials int
	}{
		"takes no login":          {url: open.URL, auth: noGrant, want: "ready", dials: 1},
		"keyed by a header":       {url: keyed.URL, env: []string{"MCP_HEADER_X-Api-Key=k"}, auth: noGrant, want: "ready", dials: 1},
		"asks for authorization":  {url: locked.URL, auth: noGrant, want: "sign_in", dials: 1},
		"refused bearer token":    {url: locked.URL, env: []string{"MCP_BEARER_TOKEN=x"}, want: "sign_in", dials: 1},
		"tenant header, unlinked": {url: locked.URL, env: []string{"MCP_HEADER_X-Tenant=acme"}, auth: noGrant, want: "sign_in", dials: 1},
		"down":                    {url: down.URL, auth: noGrant, want: "error", dials: 1},
		"linked and answering":    {url: open.URL, auth: MCPAuthorization{Supported: true, Authorized: true}, want: "connected", dials: 1},
		"linked and refused now":  {url: locked.URL, auth: MCPAuthorization{Supported: true, Authorized: true}, want: "sign_in", dials: 1},
		"consent expired or gone": {url: open.URL, auth: MCPAuthorization{Supported: true, Expired: true}, want: "sign_in"},
		"grant store unreadable":  {url: open.URL, err: errors.New("grant store down"), want: "error"},
	} {
		t.Run(name, func(t *testing.T) {
			server := mcp.ManagedServer{Type: mcp.ServerTypeStreamableHTTP, URL: tc.url, Env: tc.env}
			board := &scriptedMCPBoard{doc: mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"linear": server}}}
			board.probe = func(ctx context.Context, name string, server mcp.ManagedServer) mcp.ProbeResult {
				return mcp.ProbeServerWithOptions(ctx, name, server, mcp.RuntimeEgressPolicy(false, server), mcp.SessionOptions{})
			}
			s := govServer(GovernanceProviders{MCP: board})
			s.probeTimeout = 10 * time.Second
			s.SetMCPAuthorizations(scriptedAccounts{state: tc.auth, err: tc.err})
			state, _, errText := lookAt(t, s, "linear")
			if state != tc.want || len(board.probed) != tc.dials {
				t.Errorf("state %q, dials %v (%s); want %q, %d", state, board.probed, errText, tc.want, tc.dials)
			}
			if state == "error" && errText == "" {
				t.Error("an error with no reason")
			}
			if state == "sign_in" && errText != "" {
				t.Errorf("an account wanted is no fault, yet err = %q", errText)
			}
		})
	}
}

// A server can answer the look and still have none of its tools in Aura, which is then not ready.
func TestProbeOfAServerAuraDoesNotHave(t *testing.T) {
	for name, tc := range map[string]struct {
		tools             int
		mounted, mounting bool
		linked            bool
		want              string
	}{
		"mounted":                  {tools: 4, mounted: true, want: "ready"},
		"mounted and linked":       {tools: 4, mounted: true, linked: true, want: "connected"},
		"mounted, being remounted": {tools: 4, mounted: true, mounting: true, want: "ready"},
		"a mount still to come":    {tools: 4, mounting: true, want: "starting"},
		"linked, still to come":    {tools: 4, mounting: true, linked: true, want: "starting"},
		"no mount to come":         {tools: 4, want: "error"},
		"linked, no mount to come": {tools: 4, linked: true, want: "error"},
		"no tools to have":         {want: "ready"},
	} {
		t.Run(name, func(t *testing.T) {
			board := &scriptedMCPBoard{
				doc:     mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"maps": {Type: mcp.ServerTypeStreamableHTTP, URL: "https://maps.test/mcp"}}},
				mounted: map[string]bool{"maps": tc.mounted}, mounting: map[string]bool{"maps": tc.mounting},
				probe: func(_ context.Context, name string, _ mcp.ManagedServer) mcp.ProbeResult {
					return mcp.ProbeResult{Name: name, OK: true, ToolCount: tc.tools}
				},
			}
			s := govServer(GovernanceProviders{MCP: board})
			s.SetMCPAuthorizations(scriptedAccounts{state: MCPAuthorization{Supported: true, Authorized: tc.linked}})
			state, _, errText := lookAt(t, s, "maps")
			if state != tc.want {
				t.Errorf("state = %q (%s), want %q", state, errText, tc.want)
			}
			if (state == "error") != (errText != "") {
				t.Errorf("state %q with the reason %q: a fault has one, anything else has none", state, errText)
			}
		})
	}
}

// Aura uses nothing of a blocked server, so there is nothing to ask it.
func TestProbeOfABlockedServerDialsNothing(t *testing.T) {
	doc := boxDoc("recipe:gridcraft")
	server := doc.MCPServers["sheets"]
	server.Trust = mcp.ManagedTrust{Class: mcp.TrustBlocked}
	doc.MCPServers["sheets"] = server
	board := &scriptedMCPBoard{doc: doc, inBox: true, boxStates: []usersandbox.BoxState{usersandbox.BoxRunning}}
	state, _, _ := lookAt(t, govServer(GovernanceProviders{MCP: board}), "sheets")
	if state != "off" || len(board.probed) != 0 || board.boxAsked != 0 {
		t.Errorf("state %q, dials %v, box asked %d; want off and nothing asked", state, board.probed, board.boxAsked)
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
