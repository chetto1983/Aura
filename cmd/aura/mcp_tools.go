package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync"

	"github.com/chetto1983/aura/internal/browsercontrol"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/mcpoauth"
)

func mcpTools(ctx context.Context, args []string, out io.Writer) error {
	if len(args) < 1 || len(args) > 2 {
		return fmt.Errorf("usage: aura mcp tools <name> [--json]")
	}
	jsonOutput := false
	if len(args) == 2 {
		if args[1] != "--json" {
			return fmt.Errorf("usage: aura mcp tools <name> [--json]")
		}
		jsonOutput = true
	}
	name := args[0]
	if server, ok, err := effectiveManagedMCPServer(name); err != nil {
		return err
	} else if ok {
		session, advertised, err := openAndListManagedMCPTools(ctx, name, server)
		if err != nil {
			return err
		}
		defer func() { _ = session.Close() }()
		return writeMCPTools(out, advertised, jsonOutput)
	}
	cfg, err := effectiveMCPServer(name)
	if err != nil {
		return err
	}
	session, advertised, err := openAndListMCPTools(ctx, name, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = session.Close() }()
	return writeMCPTools(out, advertised, jsonOutput)
}

func writeMCPTools(out io.Writer, advertised []*sdkmcp.Tool, jsonOutput bool) error {
	sort.Slice(advertised, func(i, j int) bool { return advertised[i].Name < advertised[j].Name })
	if jsonOutput {
		return json.NewEncoder(out).Encode(advertised)
	}
	for _, t := range advertised {
		if err := writef(out, "%s\tmounted\t%s\n",
			t.Name,
			firstMCPDescriptionLine(t.Description),
		); err != nil {
			return err
		}
	}
	return nil
}

func effectiveManagedMCPServer(name string) (mcp.ManagedServer, bool, error) {
	_, policies, err := mcpRuntimeSet()
	if err != nil {
		return mcp.ManagedServer{}, false, err
	}
	server, ok := policies[name]
	return server, ok, nil
}

func effectiveMCPServer(name string) (mcp.ServerConfig, error) {
	servers, _, err := mcpRuntimeSet()
	if err != nil {
		return mcp.ServerConfig{}, err
	}
	server, ok := servers[name]
	if !ok {
		return mcp.ServerConfig{}, fmt.Errorf("MCP server %q is not configured or is disabled", name)
	}
	return server, nil
}

func runtimeMCPEgressPolicy(server mcp.ManagedServer) mcp.EgressPolicy {
	cfg := config.LoadDB()
	return mcp.RuntimeEgressPolicy(cfg.Profile.Strict(), server)
}

// openManagedMCPSession opens a managed server's session through the SDK. Renamed
// from its pre-SDK "...Transport" name: that word now names a specific, different
// SDK type, and keeping the old name would mislead a future reader. A call whose ctx
// carries a run (tools.WithRequestID) names it in the actor headers the bridge sends,
// which is how `aura memory remember` attributes its write (D-10); any other call sends
// none.
func openManagedMCPSession(ctx context.Context, name string, server mcp.ManagedServer) (*sdkmcp.ClientSession, error) {
	return mcp.OpenSDKSession(ctx, name, server, runtimeMCPEgressPolicy(server), mcp.SessionOptions{
		OAuth:      runtimeMCPOAuth(ctx),
		HeaderFunc: mcptools.ActorHeaderFunc,
	})
}

// probeManagedMCPServer is the board's per-row liveness check. It carries the same
// credentials a mount would, or an authorized server reports "dial failed" on screen while
// its tools work perfectly well in the agent. box runs a box-runtime server's probe in the
// caller's own box; the CLI has none and passes nil.
func probeManagedMCPServer(ctx context.Context, name string, server mcp.ManagedServer, box mcp.BoxLauncher) mcp.ProbeResult {
	return mcp.ProbeServerWithOptions(ctx, name, server, runtimeMCPEgressPolicy(server), mcp.SessionOptions{
		OAuth: runtimeMCPOAuth(ctx),
		Box:   box,
	})
}

func openAndListMCPTools(ctx context.Context, name string, cfg mcp.ServerConfig) (*sdkmcp.ClientSession, []*sdkmcp.Tool, error) {
	ctx, cancel := context.WithTimeout(ctx, mcpProbeTimeout)
	defer cancel()
	session, err := mcp.OpenSDKSessionForConfig(ctx, ctx, name, cfg, mcp.SessionOptions{})
	if err != nil {
		return nil, nil, err
	}
	advertised, err := mcp.DrainTools(ctx, session)
	if err != nil {
		mcp.ReleaseSession(session)
		return nil, nil, err
	}
	return session, advertised, nil
}

func openAndListManagedMCPTools(ctx context.Context, name string, server mcp.ManagedServer) (*sdkmcp.ClientSession, []*sdkmcp.Tool, error) {
	ctx, cancel := context.WithTimeout(ctx, mcpProbeTimeout)
	defer cancel()
	var (
		session *sdkmcp.ClientSession
		err     error
	)
	if strings.TrimSpace(server.Type) == mcp.ServerTypeStreamableHTTP || strings.TrimSpace(server.URL) != "" {
		session, err = openManagedMCPSession(ctx, name, server)
	} else {
		cfg, cfgErr := mcpmanager.RuntimeLaunchConfig(name, server)
		if cfgErr != nil {
			return nil, nil, cfgErr
		}
		session, err = mcp.OpenSDKSessionForConfig(ctx, ctx, name, cfg, mcp.SessionOptions{})
	}
	if err != nil {
		return nil, nil, err
	}
	advertised, err := mcp.DrainTools(ctx, session)
	if err != nil {
		mcp.ReleaseSession(session)
		return nil, nil, err
	}
	return session, advertised, nil
}

// callSessionPayload calls tool on session and decodes its result through the shared
// domain-outcome chain — the ONE CLI decode site in the tree (RESEARCH Pitfall 1;
// mirrors bridge_supervisor.go's decodeResult). server names the MCP server the
// session belongs to, for the decoded error's "mcp %q: tool ..." shape.
//
// A context with no identity is refused before the call: the OAuth bearer of the
// session opened from it, not the tool request, carries that subject to the server.
func callSessionPayload(ctx context.Context, session *sdkmcp.ClientSession, server, tool string, args map[string]any) (mcp.ToolPayload, error) {
	if identityctx.IdentityID(ctx) == "" {
		return mcp.ToolPayload{}, errors.New(
			"the call has no identity to scope to: resolve the operator identity before calling")
	}
	res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return mcp.ToolPayload{}, err
	}
	payload, isErr := mcp.DecodeToolPayload(res)
	if isErr {
		return mcp.ToolPayload{}, mcp.DecodeToolCallError(server, tool, payload.Text)
	}
	return payload, nil
}

// callSessionText is callSessionPayload's text, for the callers that read nothing else.
func callSessionText(ctx context.Context, session *sdkmcp.ClientSession, server, tool string, args map[string]any) (string, error) {
	payload, err := callSessionPayload(ctx, session, server, tool, args)
	return payload.Text, err
}

func firstMCPDescriptionLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}

func toolCount(n int) string {
	if n == 1 {
		return "1 tool"
	}
	return fmt.Sprintf("%d tools", n)
}

var (
	grantsOnce sync.Once
	grants     mcp.GrantStore
)

// runtimeMCPOAuth is the ONE answer to "which credentials does a session to this server
// carry", the twin of runtimeMCPEgressPolicy's "where may it reach".
//
// It exists because there were three: the boot mount, the post-authorization mount and the
// board probe each built their own SessionOptions, and each forgot something different —
// so a server the human had just authorized mounted at boot, failed the mount that
// followed the consent, and showed "dial failed" on the board, all at the same time, all
// from the same missing store. One resolver, three callers.
//
// The store is supplied ONLY when ctx carries an identity. It refuses an identity-less
// context by design (a token belongs to a person), so handing it one turns every internal
// sidecar's mount into "no identity on context" — measured 2026-08-24, when calendar spent
// 40 retries on it for a server that has no authorization to do.
func runtimeMCPOAuth(ctx context.Context) mcp.OAuthOptions {
	if strings.TrimSpace(identityctx.IdentityID(ctx)) == "" {
		return mcp.OAuthOptions{}
	}
	grantsOnce.Do(func() {
		pool, cfg, err := mcpDB(ctx)
		if err != nil {
			slog.Warn("mcp oauth: no grant store; an authorized server will not mount", "err", err)
			return
		}
		if strings.TrimSpace(cfg.AuthulaSecret) == "" {
			return
		}
		store, err := mcpoauth.NewStore(pool, cfg.AuthulaSecret)
		if err != nil {
			slog.Warn("mcp oauth: no grant store; an authorized server will not mount", "err", err)
			return
		}
		grants = store
	})
	if grants == nil {
		return mcp.OAuthOptions{}
	}
	// No Fetcher anywhere: every caller here is unattended (a boot, a probe, a mount that
	// follows a consent already completed). A server with no stored grant must refuse with
	// the instruction to authorize it, not wait on a browser nobody is at.
	return mcp.OAuthOptions{Store: grants}
}

// mcpMountOptions is the option set every runtime mount of a managed server uses --
// at boot and live after an authorization -- so neither can forget one the other
// carries. That already happened once with the grant store (runtimeMCPOAuth).
func mcpMountOptions(ctx context.Context, strict bool, server mcp.ManagedServer, handles *runtimeToolHandles) mcptools.MountOptions {
	oauth := runtimeMCPOAuth(ctx)
	// With no grant there is only a question to ask: registering a client with the server's
	// authorization server at every boot would lead to no consent.
	oauth.LookOnly = mountsWithoutGrant(ctx)
	return mcptools.MountOptions{
		Egress:      mcp.RuntimeEgressPolicy(strict, server),
		Views:       handles.MCPViews,
		OAuth:       oauth,
		Files:       handles.MCPFiles,
		Box:         handles.MCPBox,
		Elicitation: handles.Elicitation,
		Browser:     browserControl(handles.Browser),
		BrowserBox:  handles.BrowserBox,
		Admins:      handles.Admins,
		Location:    handles.Location,
	}
}

// browserControl keeps a nil registry a nil interface: a typed nil would read as wired and
// panic on its first lock.
func browserControl(r *browsercontrol.Registry) mcptools.BrowserControl {
	if r == nil {
		return nil
	}
	return r
}

// crmAdmins keeps a nil store a nil interface, as browserControl does: a typed nil would
// read as wired and panic on the first CRM call.
func crmAdmins(store *identity.Store) mcptools.Administrators {
	if store == nil {
		return nil
	}
	return store
}

// stdioMountOptions carries the runtime choices needed by a stdio-configured server.
func stdioMountOptions(handles *runtimeToolHandles) mcptools.MountOptions {
	return mcptools.MountOptions{Files: handles.MCPFiles, Elicitation: handles.Elicitation}
}
