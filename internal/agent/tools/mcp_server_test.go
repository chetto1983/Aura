package tools

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

const (
	mcpOperator = "operator-1"
	mapsURL     = "https://mapstools.googleapis.com/mcp"
	mapsCockpit = `Strumenti → Connettori → "maps-aura-misura" → "Dettagli tecnici" → "Modifica ambiente"`
)

// fakeMCPServerBackend answers as cmd/aura's adapter does, recording what reached it.
type fakeMCPServerBackend struct {
	admins     map[string]bool
	servers    map[string]mcp.ManagedServer
	removable  map[string]bool
	probe      *mcp.ProbeResult
	installErr error
	installs   []MCPServerInstall
	removes    []string
	actors     []string
}

func newFakeMCPServerBackend() *fakeMCPServerBackend {
	return &fakeMCPServerBackend{
		admins:    map[string]bool{mcpOperator: true},
		servers:   map[string]mcp.ManagedServer{},
		removable: map[string]bool{},
		probe:     &mcp.ProbeResult{OK: true, ToolCount: 3},
	}
}

func (f *fakeMCPServerBackend) MayAdminister(_ context.Context, id string) (bool, error) {
	return f.admins[id], nil
}
func (f *fakeMCPServerBackend) Servers() mcp.ManagedConfig {
	return mcp.ManagedConfig{MCPServers: f.servers}
}
func (f *fakeMCPServerBackend) RemovableServers() map[string]bool { return f.removable }
func (f *fakeMCPServerBackend) Mounted(name string) bool          { _, ok := f.servers[name]; return ok }
func (f *fakeMCPServerBackend) Install(_ context.Context, actor string, req MCPServerInstall) (*mcp.ProbeResult, error) {
	f.installs = append(f.installs, req)
	f.actors = append(f.actors, actor)
	if f.installErr != nil {
		return nil, f.installErr
	}
	return f.probe, nil
}
func (f *fakeMCPServerBackend) Remove(_ context.Context, actor, name string) error {
	f.removes = append(f.removes, name)
	f.actors = append(f.actors, actor)
	delete(f.servers, name)
	return nil
}

func runMCPServer(t *testing.T, tool *MCPServerTool, ctx context.Context, identity, args string) (ToolResult, error) {
	t.Helper()
	ctx = WithToolCallContext(ctx, "conv-mcp", "call-1", t.TempDir(), 1<<16)
	return tool.Execute(identityctx.WithIdentityID(ctx, identity), json.RawMessage(args))
}

func TestMCPServerRefusesNonOperator(t *testing.T) {
	backend := newFakeMCPServerBackend()
	tool := &MCPServerTool{Backend: backend}
	for _, args := range []string{
		`{"action":"list"}`,
		`{"action":"add","name":"maps-aura-misura","url":"` + mapsURL + `"}`,
	} {
		_, err := runMCPServer(t, tool, context.Background(), "someone-else", args)
		if err == nil || !strings.Contains(err.Error(), "Strumenti → Connettori") {
			t.Errorf("%s: err = %v, want the operator refusal", args, err)
		}
	}
	if len(backend.installs) != 0 {
		t.Fatalf("installs = %v, want none", backend.installs)
	}
}

func TestMCPServerAddRemote(t *testing.T) {
	backend := newFakeMCPServerBackend()
	tool := &MCPServerTool{Backend: backend}
	res, err := runMCPServer(t, tool, context.Background(), mcpOperator,
		`{"action":"add","name":"maps-aura-misura","url":"`+mapsURL+`","headers":["X-Goog-Api-Key"]}`)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	want := MCPServerInstall{Name: "maps-aura-misura", URL: mapsURL, Env: []string{"MCP_HEADER_X-Goog-Api-Key="}}
	if len(backend.installs) != 1 || !sameInstall(backend.installs[0], want) || backend.actors[0] != mcpOperator {
		t.Fatalf("installs = %#v by %v, want %#v", backend.installs, backend.actors, want)
	}
	for _, s := range []string{"X-Goog-Api-Key", mapsCockpit, "3 tools"} {
		if !strings.Contains(res.Preview, s) {
			t.Errorf("reply lacks %q:\n%s", s, res.Preview)
		}
	}
}

func TestMCPServerAddRemoteBearer(t *testing.T) {
	backend := newFakeMCPServerBackend()
	tool := &MCPServerTool{Backend: backend}
	if _, err := runMCPServer(t, tool, context.Background(), mcpOperator,
		`{"action":"add","name":"gh-aura-misura","url":"https://api.example.test/mcp","bearer":true}`); err != nil {
		t.Fatalf("add: %v", err)
	}
	if len(backend.installs) != 1 || !slices.Equal(backend.installs[0].Env, []string{"MCP_BEARER_TOKEN="}) {
		t.Fatalf("installs = %#v", backend.installs)
	}
}

func TestMCPServerAddRefusals(t *testing.T) {
	for _, tc := range []struct{ name, args, want string }{
		{"http", `{"action":"add","name":"x","url":"http://example.com/mcp"}`, "https"},
		{"no name", `{"action":"add","url":"` + mapsURL + `"}`, "name"},
		{"no url", `{"action":"add","name":"x"}`, "url"},
		{"bad header", `{"action":"add","name":"x","url":"` + mapsURL + `","headers":["X_Key"]}`, "HTTP field name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := newFakeMCPServerBackend()
			_, err := runMCPServer(t, &MCPServerTool{Backend: backend}, context.Background(), mcpOperator, tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(backend.installs) != 0 {
				t.Fatalf("err = %v (installs %v), want %q and no install", err, backend.installs, tc.want)
			}
		})
	}
}

func TestMCPServerAddRefusesValueInName(t *testing.T) {
	backend := newFakeMCPServerBackend()
	_, err := runMCPServer(t, &MCPServerTool{Backend: backend}, context.Background(), mcpOperator,
		`{"action":"add","name":"x","url":"`+mapsURL+`","headers":["X-Goog-Api-Key=AIzaSECRET"]}`)
	if err == nil || !strings.Contains(err.Error(), "names only") || strings.Contains(err.Error(), "AIzaSECRET") {
		t.Fatalf("err = %v, want the names-only refusal without the value", err)
	}
	if len(backend.installs) != 0 {
		t.Fatalf("installs = %v", backend.installs)
	}
}

func TestMCPServerAddDuplicateHeader(t *testing.T) {
	backend := newFakeMCPServerBackend()
	_, err := runMCPServer(t, &MCPServerTool{Backend: backend}, context.Background(), mcpOperator,
		`{"action":"add","name":"x","url":"`+mapsURL+`","headers":["X-Key","x-key"]}`)
	if err == nil || len(backend.installs) != 0 {
		t.Fatalf("err = %v, installs %v, want a refusal", err, backend.installs)
	}
}

func TestMCPServerAddExistingName(t *testing.T) {
	backend := newFakeMCPServerBackend()
	backend.installErr = ErrMCPServerExists
	_, err := runMCPServer(t, &MCPServerTool{Backend: backend}, context.Background(), mcpOperator,
		`{"action":"add","name":"maps-aura-misura","url":"`+mapsURL+`"}`)
	if err == nil || !strings.Contains(err.Error(), "already installed") {
		t.Fatalf("err = %v", err)
	}
}

func TestMCPServerAddReportsFailedProbe(t *testing.T) {
	backend := newFakeMCPServerBackend()
	backend.probe = &mcp.ProbeResult{OK: false, Err: "HTTP 401"}
	res, err := runMCPServer(t, &MCPServerTool{Backend: backend}, context.Background(), mcpOperator,
		`{"action":"add","name":"maps-aura-misura","url":"`+mapsURL+`","headers":["X-Goog-Api-Key"]}`)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if !strings.Contains(res.Preview, "HTTP 401") || !strings.Contains(res.Preview, mapsCockpit) {
		t.Fatalf("reply = %s", res.Preview)
	}
}

func TestMCPServerMutationsRefusedUnobserved(t *testing.T) {
	backend := newFakeMCPServerBackend()
	backend.servers["maps-aura-misura"] = mcp.ManagedServer{URL: mapsURL}
	backend.removable["maps-aura-misura"] = true
	ctx := WithUnobservedDispatch(context.Background())
	for _, args := range []string{
		`{"action":"add","name":"x","url":"` + mapsURL + `"}`,
	} {
		_, err := runMCPServer(t, &MCPServerTool{Backend: backend}, ctx, mcpOperator, args)
		if _, ok := errors.AsType[*OperatorRequiredError](err); !ok {
			t.Errorf("%s: err = %v, want OperatorRequiredError", args, err)
		}
	}
	if len(backend.installs) != 0 || len(backend.removes) != 0 {
		t.Fatalf("installs %v removes %v, want none", backend.installs, backend.removes)
	}
}

func TestMCPServerList(t *testing.T) {
	backend := newFakeMCPServerBackend()
	backend.servers["maps"] = mcp.ManagedServer{URL: mapsURL, Env: []string{"MCP_HEADER_X-Goog-Api-Key=secretvalue", "MCP_BEARER_TOKEN=tok123"}}
	backend.servers["time"] = mcp.ManagedServer{Command: "uvx", Args: []string{"mcp-server-time"}, Env: []string{"TZ=Europe/Rome"},
		Runtime: mcp.ManagedRuntime{Kind: mcp.RuntimeKindBox}}
	backend.removable["maps"] = true
	for _, ctx := range []context.Context{context.Background(), WithUnobservedDispatch(context.Background())} {
		res, err := runMCPServer(t, &MCPServerTool{Backend: backend}, ctx, mcpOperator, `{"action":"list"}`)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		for _, s := range []string{"maps", "https://mapstools.googleapis.com/…", "X-Goog-Api-Key", "Bearer", "time", "uvx mcp-server-time", "TZ", "box"} {
			if !strings.Contains(res.Preview, s) {
				t.Errorf("list lacks %q:\n%s", s, res.Preview)
			}
		}
		for _, s := range []string{"secretvalue", "tok123", "Europe/Rome"} {
			if strings.Contains(res.Preview, s) {
				t.Errorf("list leaks %q:\n%s", s, res.Preview)
			}
		}
	}
}

func TestMCPServerNoBackend(t *testing.T) {
	_, err := runMCPServer(t, &MCPServerTool{}, context.Background(), mcpOperator, `{"action":"list"}`)
	if err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("err = %v", err)
	}
}

func sameInstall(a, b MCPServerInstall) bool {
	return a.Name == b.Name && a.URL == b.URL && a.Command == b.Command && a.Box == b.Box &&
		slices.Equal(a.Args, b.Args) && slices.Equal(a.Env, b.Env)
}

func TestStdioLaunch(t *testing.T) {
	for _, tc := range []struct {
		hint, pkg, version string
		args               []string
		wantCmd            string
		wantArgs           []string
	}{
		{"npx", "@modelcontextprotocol/server-everything", "1.2.0", []string{"stdio"}, "npx", []string{"-y", "@modelcontextprotocol/server-everything@1.2.0", "stdio"}},
		{"npx", "@scope/pkg", "", nil, "npx", []string{"-y", "@scope/pkg"}},
		{"uvx", "mcp-server-time", "", nil, "uvx", []string{"mcp-server-time"}},
		// uv documents the bare form as command@<version> (docs.astral.sh/uv/guides/tools).
		{"uvx", "mcp-server-time", "0.6.2", []string{"--local-timezone", "Europe/Rome"}, "uvx", []string{"mcp-server-time@0.6.2", "--local-timezone", "Europe/Rome"}},
	} {
		cmd, args, err := stdioLaunch(tc.hint, tc.pkg, tc.version, tc.args)
		if err != nil || cmd != tc.wantCmd || !slices.Equal(args, tc.wantArgs) {
			t.Errorf("stdioLaunch(%q, %q, %q) = %q %q, %v; want %q %q", tc.hint, tc.pkg, tc.version, cmd, args, err, tc.wantCmd, tc.wantArgs)
		}
	}
	for _, hint := range []string{"docker", "node", ""} {
		if _, _, err := stdioLaunch(hint, "pkg", "", nil); err == nil || !strings.Contains(err.Error(), "npx or uvx") {
			t.Errorf("stdioLaunch(%q) err = %v", hint, err)
		}
	}
	if _, _, err := stdioLaunch("npx", "pkg", "1 2", nil); err == nil {
		t.Error("a version with a space must be refused")
	}
}

func TestMCPServerAddStdio(t *testing.T) {
	backend := newFakeMCPServerBackend()
	res, err := runMCPServer(t, &MCPServerTool{Backend: backend}, context.Background(), mcpOperator,
		`{"action":"add","name":"time-aura-misura","runtime_hint":"uvx","package":"mcp-server-time","env":["TZ_KEY"]}`)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	want := MCPServerInstall{Name: "time-aura-misura", Command: "uvx", Args: []string{"mcp-server-time"}, Env: []string{"TZ_KEY="}, Box: true}
	if len(backend.installs) != 1 || !sameInstall(backend.installs[0], want) {
		t.Fatalf("installs = %#v, want %#v", backend.installs, want)
	}
	if !strings.Contains(res.Preview, "TZ_KEY") || !strings.Contains(res.Preview, `Strumenti → Connettori → "time-aura-misura"`) {
		t.Fatalf("reply = %s", res.Preview)
	}
}

func TestMCPServerAddStdioRefusals(t *testing.T) {
	for _, tc := range []struct{ name, args, want, absent string }{
		{"value in env", `{"action":"add","name":"x","runtime_hint":"npx","package":"p","env":["TOKEN=abc"]}`, "names only", "abc"},
		{"bad env name", `{"action":"add","name":"x","runtime_hint":"npx","package":"p","env":["1BAD"]}`, "environment variable name", ""},
		{"value after a space", `{"action":"add","name":"x","runtime_hint":"npx","package":"p","env":["TOKEN abc"]}`, "names only", "abc"},
		{"duplicate env", `{"action":"add","name":"x","runtime_hint":"npx","package":"p","env":["A","A"]}`, "twice", ""},
		{"url and package", `{"action":"add","name":"x","url":"` + mapsURL + `","runtime_hint":"npx","package":"p"}`, "not both", ""},
		{"docker", `{"action":"add","name":"x","runtime_hint":"docker","package":"p"}`, "npx or uvx", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := newFakeMCPServerBackend()
			_, err := runMCPServer(t, &MCPServerTool{Backend: backend}, context.Background(), mcpOperator, tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) || (tc.absent != "" && strings.Contains(err.Error(), tc.absent)) || len(backend.installs) != 0 {
				t.Fatalf("err = %v (installs %v), want %q", err, backend.installs, tc.want)
			}
		})
	}
}

func TestMCPServerAddStdioHandshakeFailed(t *testing.T) {
	backend := newFakeMCPServerBackend()
	backend.installErr = errors.New(`verify "x": the server did not complete an MCP handshake, so it was not installed: exit 1`)
	_, err := runMCPServer(t, &MCPServerTool{Backend: backend}, context.Background(), mcpOperator,
		`{"action":"add","name":"x","runtime_hint":"npx","package":"p","env":["API_KEY"]}`)
	if err == nil || !strings.Contains(err.Error(), "did not complete an MCP handshake") ||
		!strings.Contains(err.Error(), "install it from the cockpit (Strumenti → Connettori → install) with the key filled in") {
		t.Fatalf("err = %v", err)
	}
}

func removableMaps(backend *fakeMCPServerBackend) {
	backend.servers["maps-aura-misura"] = mcp.ManagedServer{URL: mapsURL, Env: []string{"MCP_HEADER_X-Goog-Api-Key=secretvalue"}}
	backend.removable["maps-aura-misura"] = true
}

func reviewMCPRemove(t *testing.T, tool *MCPServerTool, args string) CallReview {
	t.Helper()
	ctx := identityctx.WithIdentityID(WithToolCallContext(t.Context(), "conv-mcp", "call-1", t.TempDir(), 1<<16), mcpOperator)
	review, err := tool.ReviewCall(ctx, json.RawMessage(args))
	if err != nil {
		t.Fatalf("ReviewCall(%s): %v", args, err)
	}
	return review
}

func acceptMCPRemove(review CallReview) ApprovedCall {
	return ApprovedCall{
		ConversationID: "conv-mcp", ToolCallID: "call-1", ToolName: "mcp_server",
		Arguments: review.ExecuteArgs, Fingerprint: CallFingerprint(review.ExecuteArgs), OperatorID: mcpOperator,
	}
}

func TestMCPServerReviewRemoveCard(t *testing.T) {
	backend := newFakeMCPServerBackend()
	removableMaps(backend)
	review := reviewMCPRemove(t, &MCPServerTool{Backend: backend}, `{"action":"remove","name":"maps-aura-misura"}`)
	if !review.Needed || review.Presentation.Key != "approval.mcp.remove" {
		t.Fatalf("review = %#v", review)
	}
	for _, s := range []string{`server: "maps-aura-misura"`, `runs: "https://mapstools.googleapis.com/…"`, "credentials deleted: header X-Goog-Api-Key"} {
		if !strings.Contains(review.Question, s) {
			t.Errorf("card lacks %q:\n%s", s, review.Question)
		}
	}
	if strings.Contains(review.Question, "secretvalue") {
		t.Fatalf("card leaks the value:\n%s", review.Question)
	}
	for _, args := range []string{`{"action":"list"}`, `{"action":"add","name":"x","url":"` + mapsURL + `"}`} {
		if r := reviewMCPRemove(t, &MCPServerTool{Backend: backend}, args); r.Needed {
			t.Errorf("%s needs no card, got %#v", args, r)
		}
	}
}

func TestMCPServerReviewRemoveNotRemovable(t *testing.T) {
	backend := newFakeMCPServerBackend()
	backend.servers["memory"] = mcp.ManagedServer{URL: "http://aura-memory:8080/mcp"}
	tool := &MCPServerTool{Backend: backend}
	if r := reviewMCPRemove(t, tool, `{"action":"remove","name":"memory"}`); r.Needed {
		t.Fatalf("a recipe that cannot be removed got a card: %#v", r)
	}
	_, err := runMCPServer(t, tool, context.Background(), mcpOperator, `{"action":"remove","name":"memory"}`)
	if err == nil || !strings.Contains(err.Error(), "cannot be removed") || !strings.Contains(err.Error(), "disable it") {
		t.Fatalf("err = %v", err)
	}
	_, err = runMCPServer(t, tool, context.Background(), mcpOperator, `{"action":"remove","name":"nope"}`)
	if err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("unknown: err = %v", err)
	}
}

func TestMCPServerRemoveWithoutAcceptRefused(t *testing.T) {
	backend := newFakeMCPServerBackend()
	removableMaps(backend)
	_, err := runMCPServer(t, &MCPServerTool{Backend: backend}, context.Background(), mcpOperator, `{"action":"remove","name":"maps-aura-misura"}`)
	if _, ok := errors.AsType[*OperatorRequiredError](err); !ok || len(backend.removes) != 0 {
		t.Fatalf("err = %v, removes %v", err, backend.removes)
	}
}

func TestMCPServerRemoveAccepted(t *testing.T) {
	backend := newFakeMCPServerBackend()
	removableMaps(backend)
	tool := &MCPServerTool{Backend: backend}
	review := reviewMCPRemove(t, tool, `{"action":"remove","name":"maps-aura-misura"}`)
	ctx := WithApprovedCalls(context.Background(), []ApprovedCall{acceptMCPRemove(review)})
	res, err := runMCPServer(t, tool, ctx, mcpOperator, string(review.ExecuteArgs))
	if err != nil || !slices.Equal(backend.removes, []string{"maps-aura-misura"}) || backend.actors[0] != mcpOperator {
		t.Fatalf("remove: %v, removes %v by %v", err, backend.removes, backend.actors)
	}
	if !strings.Contains(res.Preview, "maps-aura-misura") {
		t.Fatalf("reply = %s", res.Preview)
	}
}

func TestMCPServerRemoveRefusesChangedServer(t *testing.T) {
	backend := newFakeMCPServerBackend()
	removableMaps(backend)
	tool := &MCPServerTool{Backend: backend}
	review := reviewMCPRemove(t, tool, `{"action":"remove","name":"maps-aura-misura"}`)
	backend.servers["maps-aura-misura"] = mcp.ManagedServer{URL: "https://other.example/mcp"}
	ctx := WithApprovedCalls(context.Background(), []ApprovedCall{acceptMCPRemove(review)})
	_, err := runMCPServer(t, tool, ctx, mcpOperator, string(review.ExecuteArgs))
	if err == nil || !strings.Contains(err.Error(), "changed since") || len(backend.removes) != 0 {
		t.Fatalf("err = %v, removes %v", err, backend.removes)
	}
}

func TestMCPServerRemoveRefusedUnobserved(t *testing.T) {
	backend := newFakeMCPServerBackend()
	removableMaps(backend)
	tool := &MCPServerTool{Backend: backend}
	review := reviewMCPRemove(t, tool, `{"action":"remove","name":"maps-aura-misura"}`)
	ctx := WithUnobservedDispatch(WithApprovedCalls(context.Background(), []ApprovedCall{acceptMCPRemove(review)}))
	_, err := runMCPServer(t, tool, ctx, mcpOperator, string(review.ExecuteArgs))
	if _, ok := errors.AsType[*OperatorRequiredError](err); !ok || len(backend.removes) != 0 {
		t.Fatalf("err = %v, removes %v", err, backend.removes)
	}
}

func TestMCPServerAddRefusesValueAfterSeparator(t *testing.T) {
	for _, header := range []string{"X-Goog-Api-Key: AIzaSECRET", "Bearer AIzaSECRET"} {
		backend := newFakeMCPServerBackend()
		args, _ := json.Marshal(map[string]any{"action": "add", "name": "x", "url": mapsURL, "headers": []string{header}})
		_, err := runMCPServer(t, &MCPServerTool{Backend: backend}, context.Background(), mcpOperator, string(args))
		if err == nil || !strings.Contains(err.Error(), "names only") || strings.Contains(err.Error(), "AIzaSECRET") || len(backend.installs) != 0 {
			t.Errorf("%q: err = %v, installs %v", header, err, backend.installs)
		}
	}
}

// A credential the operator put in a launch line, not in env, is the cockpit's to hide too: the
// board shows neither URL nor args, so list and the removal card show where a server runs, not
// the secret in it.
func TestMCPServerHidesCredentialsInLaunch(t *testing.T) {
	backend := newFakeMCPServerBackend()
	backend.servers["pg"] = mcp.ManagedServer{Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-postgres", "postgresql://app:PGSECRET@db/app"}}
	backend.servers["zap"] = mcp.ManagedServer{URL: "https://actions.zapier.com/mcp/ZAPSECRET/sse?api_key=QUERYSECRET"}
	backend.servers["git"] = mcp.ManagedServer{Command: "uvx", Args: []string{"--from", "git+https://tok:GITSECRET@github.com/o/r", "srv"}}
	for name := range backend.servers {
		backend.removable[name] = true
	}
	tool := &MCPServerTool{Backend: backend}
	res, err := runMCPServer(t, tool, context.Background(), mcpOperator, `{"action":"list"}`)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	texts := map[string]string{"list": res.Preview}
	for name := range backend.servers {
		texts["card "+name] = reviewMCPRemove(t, tool, `{"action":"remove","name":"`+name+`"}`).Question
	}
	for where, text := range texts {
		for _, secret := range []string{"PGSECRET", "ZAPSECRET", "QUERYSECRET", "GITSECRET"} {
			if strings.Contains(text, secret) {
				t.Errorf("%s leaks %s:\n%s", where, secret, text)
			}
		}
	}
	for _, s := range []string{"@modelcontextprotocol/server-postgres", "https://actions.zapier.com", "github.com"} {
		if !strings.Contains(res.Preview, s) {
			t.Errorf("list lacks %q:\n%s", s, res.Preview)
		}
	}
}

func TestMCPServerAddRedactsProbeError(t *testing.T) {
	backend := newFakeMCPServerBackend()
	backend.probe = &mcp.ProbeResult{OK: false, Err: "401: Authorization: Bearer LEAKEDTOKEN"}
	res, err := runMCPServer(t, &MCPServerTool{Backend: backend}, context.Background(), mcpOperator,
		`{"action":"add","name":"x","url":"`+mapsURL+`","bearer":true}`)
	if err != nil || strings.Contains(res.Preview, "LEAKEDTOKEN") {
		t.Fatalf("reply = %q, %v", res.Preview, err)
	}
}

// The card's credentials line is pinned with the rest: a server re-added under the same name and
// launch but with other credentials, or another runtime, is not the one the card showed.
func TestMCPServerRemoveDigestPinsCredentialsAndRuntime(t *testing.T) {
	base := mcp.ManagedServer{Command: "npx", Args: []string{"-y", "p"}, Env: []string{"A=1"}}
	moreKeys := base
	moreKeys.Env = []string{"A=1", "B=2"}
	inBox := base
	inBox.Runtime = mcp.ManagedRuntime{Kind: mcp.RuntimeKindBox}
	newValue := base
	newValue.Env = []string{"A=changed"}
	if mcpRemoveDigest("p", base) == mcpRemoveDigest("p", moreKeys) || mcpRemoveDigest("p", base) == mcpRemoveDigest("p", inBox) {
		t.Fatal("the digest must change with the credential names and the runtime")
	}
	if mcpRemoveDigest("p", base) != mcpRemoveDigest("p", newValue) {
		t.Fatal("a changed value must not change the digest: the card never shows values")
	}
}
