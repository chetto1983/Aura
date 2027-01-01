package mcptools

import (
	"context"
	"fmt"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// MountServer spawns one stdio MCP server, mounts all advertised tools into reg,
// and returns a closer that shuts the subprocess down. On any failure (spawn,
// tools/list, name collision) it returns an error and leaves reg untouched / the
// subprocess reaped, so a misconfigured server can never half-register or leak a
// process. The closer MUST be called at agent shutdown (goleak-clean).
//
// processCtx bounds the spawned subprocess's ENTIRE lifetime (the daemon/boot
// context — must NOT be a short-lived, deferred-cancel context, see Pitfall #2);
// handshakeCtx bounds ONLY this mount attempt (the connect handshake AND the
// mount-time tools/list): a hung handshake is dropped within handshakeCtx's
// deadline without affecting processCtx or any other server sharing it. opts
// carries the per-mount choices. cmd/aura's boot mounts a stdio-configured server
// through here with stdioMountOptions (Files, Elicitation); a managed server, stdio
// or HTTP, goes through MountManagedServerWithOptions with mcpMountOptions (Egress,
// Views, OAuth, Files, Box, Elicitation) at boot and live. Every runtime mount is
// given Elicitation; `aura tools` and the one-shot pipe pass none. A stdio mount
// has no use for Egress or OAuth, which shape an HTTP connection.
func MountServer(processCtx, handshakeCtx context.Context, reg *tools.Registry, name string, cfg mcp.ServerConfig, opts MountOptions) (closer func() error, names []string, err error) {
	closer, names, _, err = mountStdioWithPolicyHost(processCtx, handshakeCtx, reg, name, cfg, defaultBridgePolicy(name), opts)
	return closer, names, err
}

// MountOptions carries the per-mount choices the composition root owns: the
// network policy resolved from the server's runtime profile, and the operator
// consent surface a server-initiated elicitation reaches (plan 45.1-06).
//
// A zero Elicitation is meaningful, not merely absent: it leaves
// SessionOptions.Elicitation nil, and a nil ClientOptions.ElicitationHandler means
// the client does NOT advertise the capability. The paths with no operator pass
// none. Every other mount passes the composition root's fallback, and a form
// asked inside a cockpit run reaches that run's own elicit.Asker first
// (elicitation_route.go).
type MountOptions struct {
	Egress      mcp.EgressPolicy
	Elicitation ElicitationConsent
	// Views is the process-wide store a mount reads its `ui://` documents into
	// (bridge_views.go). Nil means this host renders nothing, which every
	// *ViewCatalog method tolerates — so a caller with no rendering surface passes
	// nothing rather than each mount path growing an enabled/disabled branch.
	Views *mcp.ViewCatalog
	// OAuth carries the per-identity grant store so a mount can present a token the human
	// already granted. Without it the SDK has no InitialTokenSource and starts a fresh
	// authorization — which, unattended, is refused outright. That is exactly what a
	// restart did on 2026-08-24: Linear and Notion had valid stored grants, refresh tokens
	// and all, and both came back demanding a second consent because the mount was never
	// handed the store that held them.
	//
	// A zero value keeps the old behaviour, which is right for a server that needs no
	// authorization at all.
	OAuth mcp.OAuthOptions
	// Files materializes the binary content a tool result carries into the calling
	// turn's workspace (bridge_files.go). Nil means this host has none, and every
	// file is reported as not materialized.
	Files FileSink
	// Box starts a box-runtime server in the calling identity's sandbox. Nil means this
	// host has no sandbox, and such a server fails to mount instead of running here.
	Box mcp.BoxLauncher
	// Browser is the live view's control registry, read by the browser recipe's calls to
	// refuse a write while the operator drives (bridge_browser_control.go). Nil refuses
	// nothing, which is right for a host with no live view.
	Browser BrowserControl
	// BrowserBox admits the browser recipe's calls to the host and collects their downloads.
	// Nil admits every call and collects nothing.
	BrowserBox BrowserBox
	// Admins tells the team CRM, on each call, whether its caller is an Aura administrator
	// (crm_role.go). Nil seats everyone as a Member.
	Admins Administrators
	// Zone is the zone an identity reads the clock in, which the card of a CRM delete writes a
	// moment in (bridge_approval.go). Nil writes none.
	Zone func(ctx context.Context, identityID string) *time.Location
}

// MountManagedServerWithOptions opens a managed MCP server (stdio or streamable
// HTTP, resolved from its config), mounts all advertised tools into reg, and
// returns a closer for the underlying transport and the mounted host, which the
// composition root needs for every managed server, not just the memory one.
// processCtx/handshakeCtx follow MountServer's two-context contract (Pitfall #2);
// opts carries the full per-mount option set.
func MountManagedServerWithOptions(processCtx, handshakeCtx context.Context, reg *tools.Registry, name string, server mcp.ManagedServer, opts MountOptions) (closer func() error, names []string, host *MountedServer, err error) {
	policy := managedBridgePolicy(server)
	if isStreamableHTTPManagedServer(server) {
		return mountManagedHTTPHost(processCtx, handshakeCtx, reg, name, server, policy, opts)
	}

	cfg, err := managedStdioConfig(name, server)
	if err != nil {
		return nil, nil, nil, err
	}
	if cfg.Box {
		return mountBoxHost(processCtx, handshakeCtx, reg, name, cfg, policy, opts)
	}
	return mountStdioWithPolicyHost(processCtx, handshakeCtx, reg, name, cfg, policy, opts)
}

// elicitationHandlerFor returns the per-mount handler, or nil when no consent
// surface was injected. Returning a typed nil here would be a bug: the SDK tests
// ClientOptions.ElicitationHandler != nil to decide whether to advertise the
// capability, so a non-nil closure wrapping a nil surface would advertise a
// capability that always declines — the "lie told to every mounted server" plan
// 45.1-06 rejected as option C.
func elicitationHandlerFor(name string, consent ElicitationConsent) func(context.Context, *sdkmcp.ElicitRequest) (*sdkmcp.ElicitResult, error) {
	if consent == nil {
		return nil
	}
	return NewElicitationHandler(name, consent)
}

func sendingMiddleware(policy bridgePolicy, owner string) []sdkmcp.Middleware {
	if !policy.identityScoped {
		return nil
	}
	return []sdkmcp.Middleware{IdentityBindingMiddleware(owner)}
}

// configureIdentityScopedHeaders is the single production assignment point for
// host-derived headers. Non-identity mounts receive neither actor nor recall metadata;
// identity-scoped mounts derive both fresh on every request, and the team CRM its
// caller's role too.
func configureIdentityScopedHeaders(options *mcp.SessionOptions, policy bridgePolicy, admins Administrators) {
	switch {
	case !policy.identityScoped:
	case policy.recipeSource == mcp.SourceRecipeCRM:
		options.HeaderFunc = crmHeaderFunc(admins)
	default:
		options.HeaderFunc = memoryHeaderFunc
	}
}

// mountManagedHTTPHost is the streamable-HTTP mirror of mountStdioWithPolicyHost: it
// opens the raw session and lists tools via handshakeCtx (bounded exactly like the
// stdio raw discovery call), then wraps the session in a MountedServer so every
// CALL after a successful mount gets the redial-on-transport-error behavior the
// stdio branch already had.
func mountManagedHTTPHost(processCtx, handshakeCtx context.Context, reg *tools.Registry, name string, server mcp.ManagedServer, policy bridgePolicy, opts MountOptions) (closer func() error, names []string, host *MountedServer, err error) {
	handler := elicitationHandlerFor(name, opts.Elicitation)
	connect := func(_ context.Context, hctx context.Context, o mcp.SessionOptions) (*sdkmcp.ClientSession, error) {
		o.Sending = sendingMiddleware(policy, identityctx.IdentityID(hctx))
		o.Elicitation = handler
		o.OAuth = opts.OAuth
		// D-10 (Phase 51): only an identity-scoped mount (the memory/arcadedb-mcp
		// surface today) needs the host-derived actor on the wire at all -- gated
		// the same way sendingMiddleware already gates identity binding.
		configureIdentityScopedHeaders(&o, policy, opts.Admins)
		return mcp.OpenSDKSession(hctx, name, server, opts.Egress, o)
	}
	if policy.identityScoped {
		return openIdentityScopedMount(processCtx, handshakeCtx, reg, name, policy, opts, connect, 0, nil)
	}
	var srv *MountedServer
	open := func(pctx, hctx context.Context, o mcp.SessionOptions) (*sdkmcp.ClientSession, error) {
		o.ToolListChanged = srv.onToolListChanged
		return connect(pctx, hctx, o)
	}
	srv = NewMountedServer(name, open)
	return openAttachAndMount(srv, processCtx, handshakeCtx, open, reg, name, policy, opts)
}

// mountBoxHost mounts a server that runs in each identity's own box. Every identity gets its
// own process, opened in its box on its first call, so the parent is identity-scoped
// exactly like an OAuth server. The pinned browser recipe can advertise its manifest
// without boot-time discovery; actual sessions still validate it before accepting calls.
func mountBoxHost(processCtx, handshakeCtx context.Context, reg *tools.Registry, name string, cfg mcp.ServerConfig, policy bridgePolicy, opts MountOptions) (closer func() error, names []string, host *MountedServer, err error) {
	handler := elicitationHandlerFor(name, opts.Elicitation)
	connect := func(pctx, hctx context.Context, o mcp.SessionOptions) (*sdkmcp.ClientSession, error) {
		o.Sending = sendingMiddleware(policy, identityctx.IdentityID(hctx))
		o.Elicitation = handler
		o.Box = opts.Box
		return mcp.OpenSDKSessionForConfig(pctx, hctx, name, cfg, o)
	}
	var advertised []*sdkmcp.Tool
	if cfg.Browser {
		if _, ok := opts.Box.(mcp.BrowserBoxLauncher); !ok {
			return nil, nil, nil, mcp.ErrNoBox
		}
		var err error
		advertised, err = mcpmanager.BrowserTools()
		if err != nil {
			return nil, nil, nil, fmt.Errorf("browser manifest: %w", err)
		}
	}
	return openIdentityScopedMount(processCtx, handshakeCtx, reg, name, policy, opts, connect, cfg.InitTimeout, advertised)
}

// openIdentityScopedMount mounts a server whose sessions each belong to one identity. firstStart
// is the least budget each identity's first session gets (a box server's cold start); zero for
// an OAuth server.
func openIdentityScopedMount(processCtx, handshakeCtx context.Context, reg *tools.Registry, name string, policy bridgePolicy, opts MountOptions, connect openSessionFunc, firstStart time.Duration, advertised []*sdkmcp.Tool) (closer func() error, names []string, host *MountedServer, err error) {
	procCtx, cancel := context.WithCancel(processCtx)
	parent := NewMountedServer(name, nil)
	pool := newIdentitySessionPool(parent, connect, procCtx)
	pool.firstStart = firstStart
	parent.identityPool = pool
	parent.toolsVary = policy.accounts
	parent.files = opts.Files
	parent.browser = opts.Browser
	parent.browserBox = opts.BrowserBox
	parent.zone = opts.Zone

	var session *sdkmcp.ClientSession
	if advertised == nil {
		session, advertised, err = pool.openInitial(handshakeCtx)
		if err != nil {
			cancel()
			return nil, nil, nil, err
		}
	}
	names, err = mountWithAdvertisedPolicy(reg, name, parent, advertised, policy)
	if err != nil {
		_ = parent.Close()
		cancel()
		return nil, nil, nil, fmt.Errorf("mount %q: %w", name, err)
	}
	parent.trackAcceptedTools(advertised)
	if session != nil {
		hydrateViews(handshakeCtx, session, name, opts.Views, advertised, policy)
	}
	return func() error {
		defer cancel()
		return parent.Close()
	}, names, parent, nil
}

// mountStdioWithPolicyHost is the shared stdio mount body for MountServer and
// MountManagedServerWithOptions's stdio branch. It lists tools on the RAW session
// (mcp.DrainTools), so the mount-time discovery call is bounded purely by handshakeCtx.
// The supervisor is still constructed and returned as the mounted tools' owner, so
// every CALL after a successful mount gets the normal redial-on-transport-error
// behavior.
func mountStdioWithPolicyHost(processCtx, handshakeCtx context.Context, reg *tools.Registry, name string, cfg mcp.ServerConfig, policy bridgePolicy, opts MountOptions) (closer func() error, names []string, host *MountedServer, err error) {
	var srv *MountedServer
	handler := elicitationHandlerFor(name, opts.Elicitation)
	open := func(pctx, hctx context.Context, o mcp.SessionOptions) (*sdkmcp.ClientSession, error) {
		o.Sending = sendingMiddleware(policy, "")
		o.ToolListChanged = srv.onToolListChanged
		o.Elicitation = handler
		return mcp.OpenSDKSessionForConfig(pctx, hctx, name, cfg, o)
	}
	srv = NewMountedServer(name, open)
	return openAttachAndMount(srv, processCtx, handshakeCtx, open, reg, name, policy, opts)
}

// openAttachAndMount is the shared body both mount branches reduce to once
// their own openSessionFunc closure is built: open the first session, list its
// tools on the raw session bounded purely by handshakeCtx, Attach, then mount
// with the given policy — reaping the session on any failure along the way.
func openAttachAndMount(srv *MountedServer, processCtx, handshakeCtx context.Context, open openSessionFunc, reg *tools.Registry, name string, policy bridgePolicy, opts MountOptions) (closer func() error, names []string, host *MountedServer, err error) {
	srv.files = opts.Files
	srv.browser = opts.Browser
	srv.browserBox = opts.BrowserBox
	srv.zone = opts.Zone
	// Each mount attempt gets its own cancellable slice of the daemon-lifetime process
	// context, so a mount that gives up reaps the child it spawned. Without this a stdio
	// server that hangs during discovery outlives the mount that dropped it: the process
	// ctx belongs to the whole daemon, nothing else ever kills that child, and the SDK's
	// own session Close blocks on it forever (observed as a goroutine parked in
	// pipeRWC.Close). Aura spawned it, so Aura reaps it. On success ownership passes to
	// the mounted server, whose subprocess must outlive this call — cancelling processCtx
	// still propagates here, which is the D-06/D-07 lifetime contract unchanged.
	procCtx, reapChild := context.WithCancel(processCtx)
	mounted := false
	defer func() {
		if !mounted {
			reapChild()
		}
	}()
	srv.setProcessContext(procCtx)

	session, err := open(procCtx, handshakeCtx, mcp.SessionOptions{})
	if err != nil {
		return nil, nil, nil, err
	}
	advertised, err := mcp.DrainTools(handshakeCtx, session)
	if err != nil {
		// Released, not Closed: the server that just failed its bounded discovery is
		// the one whose Close would block on it (see mcp.ReleaseSession). Waiting here
		// would hand back the whole deadline the drain bound just saved.
		mcp.ReleaseSession(session)
		return nil, nil, nil, err
	}
	srv.Attach(session)

	names, err = mountWithAdvertisedPolicy(reg, name, srv, advertised, policy)
	if err != nil {
		_ = srv.Close()
		return nil, nil, nil, fmt.Errorf("mount %q: %w", name, err)
	}
	srv.trackAcceptedTools(advertised)
	// After the mount succeeded, on the SAME raw session and the same bounded
	// handshake budget: a view read that hangs must cost this mount its deadline
	// and nothing more, and it must never undo a mount that already worked.
	hydrateViews(handshakeCtx, session, name, opts.Views, advertised, policy)
	mounted = true
	return srv.Close, names, srv, nil
}

// isStreamableHTTPManagedServer resolves server's transport via the single
// canonical mcp.Classify (D-01/MCPH-01), replacing an ad hoc url/type check that
// could silently drift from Classify's own dispatch logic. A Classify error (an
// ambiguous mixed url+command entry, or an internally-inconsistent explicit
// type<->trust combination) resolves to true so the caller's HTTP branch is
// reached instead of the stdio branch: mcp.OpenSDKSession re-classifies and
// surfaces that SAME error, guaranteeing a rejected/ambiguous config can never
// silently fall through to a stdio subprocess spawn (the F-027 class this call
// site must not reintroduce).
func isStreamableHTTPManagedServer(server mcp.ManagedServer) bool {
	serverType, _, err := mcp.Classify(server)
	if err != nil {
		return true
	}
	return serverType == mcp.ServerTypeStreamableHTTP
}

func managedStdioConfig(name string, server mcp.ManagedServer) (mcp.ServerConfig, error) {
	return mcpmanager.RuntimeLaunchConfig(name, server)
}
