package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/browsercontrol"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/envutil"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"
)

// main_mcp.go is the boot half of MCP mounting: every server a boot can mount synchronously,
// its retry and timeout budget, and the shutdown that closes what it mounted.

func buildRegistryWithMCP(
	ctx context.Context,
	cfg *config.Config,
	pool *pgxpool.Pool,
	ts *cronTaskStore,
	sandboxRouter *usersandbox.SandboxRouter,
	consent mcptools.ElicitationConsent,
) (*tools.Registry, runtimeToolHandles, []func() error, error) {
	mcpServers, mcpPolicies, err := mcpRuntimeSet()
	if err != nil {
		return nil, runtimeToolHandles{}, nil, err
	}
	reg, handles := buildBaseRegistryWithHandles(cfg, ts, sandboxRouter)
	handles.MCPViews = mcp.NewViewCatalog()
	handles.ViewCallers = mcptools.NewViewCallers()
	handles.MCPMounted = &mountedMCPServers{}
	handles.MCPFiles = &tools.MCPFileSink{Router: sandboxRouter}
	handles.Elicitation = consent
	handles.MCPBox = newSandboxMCPBox(sandboxRouter)
	if sandboxRouter != nil {
		handles.BrowserBox = sandboxRouter
	}
	handles.Browser = &browsercontrol.Registry{}
	handles.Location = tools.LocationOrUTC(cfg.Timezone)
	if pool != nil {
		handles.Admins = identity.New(pool)
	}
	// The memory context always exists, a memory server or no MCP at all at boot: a memory mounted
	// later (the late mount, OAuth after the listener, an install) hands it the client through
	// setClient, and the turn preload, which holds this pointer from boot, reads it without a restart
	// (Ruling 14).
	handles.MemoryContext = newMemoryContextProvider(
		nil,
		cfg.MemoryPreloadTopK,
		time.Duration(cfg.MemoryPreloadTimeoutMS)*time.Millisecond,
	)
	if len(mcpServers) == 0 && len(mcpPolicies) == 0 {
		return reg, handles, nil, nil
	}

	seen := map[string]struct{}{}
	serverNames := make([]string, 0, len(mcpServers)+len(mcpPolicies))
	for name := range mcpServers {
		seen[name] = struct{}{}
		serverNames = append(serverNames, name)
	}
	for name := range mcpPolicies {
		if _, ok := seen[name]; ok {
			continue
		}
		serverNames = append(serverNames, name)
	}
	sort.Strings(serverNames)

	onMountFailed := onMountFailedFrom(ctx)
	mountTimeout, retryPolicy := bootMountBudget(onMountFailed != nil)
	closers := make([]func() error, 0, len(serverNames))
	for _, name := range serverNames {
		if server, managed := mcpPolicies[name]; managed && shouldDeferOAuthMount(ctx, server) {
			// A stored grant may need Aura's own token endpoint for refresh. That
			// endpoint cannot answer until serve boot has bound and started HTTP, so
			// the live mounter reconnects OAuth servers after the listener starts.
			slog.Info("mcp oauth: deferred mount until daemon listener is running", "server", name)
			continue
		}
		// D-21 fail-soft: a single dead/misconfigured server WARN-and-drops; boot
		// continues with the servers that did mount. Matches every surveyed MCP host
		// (Claude Code/Desktop, VS Code). Already-mounted servers stay registered —
		// do NOT closeMCPServers, do NOT abort. The non-deferred built-ins keep the
		// registry valid even when every MCP server is dropped (Pitfall 6).
		// A transient transport failure (the sidecar is still starting / mid-restart) is
		// retried with bounded backoff within mountTimeout; a permanent error fails at once.
		// Under serve the failure is handed to the late mount, which tries again on its
		// schedule, so the budget there is MountNow's one attempt in 15 s, not the
		// AURA_MCP_MOUNT_TIMEOUT and _RETRY_ATTEMPTS one:
		// these mounts run before the listener binds, and at 180 s each two unreachable
		// servers kept /healthz silent past aura's 390 s health window, so autoheal restarted
		// a boot that could not finish (final review f1, 2026-12-07). Every other boot has no
		// late mount and keeps the whole budget to ride out a sidecar's cold start.
		//
		// handshakeCtx is a SEPARATE, narrower context from ctx (the daemon-lifetime
		// process context): it bounds ONLY this server's mount attempt (all
		// MountWithRetry attempts + backoff share this one deadline), and is passed to
		// mountOnce as the handshake ctx while ctx itself is passed unchanged as the process
		// ctx. A hung handshake is dropped and its subprocess reaped without ctx ever being
		// touched — so an already-mounted, healthy server (whose subprocess lives on ctx) is
		// never killed once this server's mount deadline elapses (Pitfall #2).
		// A server behind OAuth is mounted as the identity that authorized it. Boot has
		// no request and therefore no identity of its own, and the grant store scopes
		// every row to one — so without this an already-authorized server comes back from
		// a restart demanding a second consent, which is what Linear and Notion did on
		// 2026-08-24. LibreChat never faces this because it connects such servers only
		// inside a request, where the user is already known (MCPManager.getUserConnection).
		mountCtx := mcpOwnerContext(ctx, cfg, pool, name, mcpPolicies[name])
		handshakeCtx, cancel := context.WithTimeout(mountCtx, mountTimeout)
		var mountedHost *mcptools.MountedServer
		sharedAdmin := false
		mountOnce := func(c context.Context) (func() error, []string, error) {
			server, managed := mcpPolicies[name]
			if !managed {
				return mcptools.MountServer(mountCtx, c, reg, name, mcpServers[name], stdioMountOptions(&handles))
			}
			closer, names, host, mountErr := openBootMount(
				mountCtx,
				c,
				reg,
				name,
				server,
				mcpMountOptions(mountCtx, cfg.Profile.Strict(), server, &handles),
			)
			if mountErr == nil {
				mountedHost = host
				handles.MCPMounted.keep(name, host)
				sharedAdmin = mcp.IsSharedAdminGoverned(server)
			}
			return closer, names, mountErr
		}
		closer, mounted, err := mcptools.MountWithRetry(handshakeCtx, name, retryPolicy, mountOnce)
		cancel()
		if err != nil {
			slog.Warn("mcp mount failed", "server", name, "err", err, "mount_timeout", mountTimeout.String())
			if onMountFailed != nil {
				onMountFailed(name)
			}
			continue
		}
		// Log the mounted tool count so a server that mounts zero tools (a degraded
		// sidecar) is visible in the boot log rather than indistinguishable from a
		// silent success — the signal that was missing when memory mounted 0 tools.
		slog.Info("mcp mounted", "server", name, "tools", len(mounted))
		if mountedHost != nil {
			if sharedAdmin {
				handles.Memory = mountedHost
				handles.MemoryContext.setClient(mountedHost)
			}
			// A server earns a callback entry by having served a document, not by
			// being mounted: the catalog is the record, so the two cannot drift.
			if handles.MCPViews.HasServer(name) {
				handles.ViewCallers.Set(name, mountedHost)
			}
		}
		closers = append(closers, closer)
	}
	return reg, handles, closers, nil
}

const (
	defaultMCPMountAttempts  = 6
	defaultMCPMountBaseDelay = time.Second
	defaultMCPMountMaxDelay  = 5 * time.Second
	defaultMCPMountTimeout   = 10 // seconds (D-06/D-07): AURA_MCP_MOUNT_TIMEOUT override
	defaultMCPShutdownSecs   = 5  // seconds (D-11): AURA_MCP_SHUTDOWN_TIMEOUT override
)

// openBootMount opens one managed server for the boot loop; a test swaps in a fake.
var openBootMount managedMountFunc = mcptools.MountManagedServerWithOptions

// bootMountBudget is one boot-path server's mount budget. Where a late mount retries what boot
// could not mount (serve) it is MountNow's: one attempt within requestMountTimeout. Everywhere
// else it is the configured retry budget. A box server's first start still gets its longer
// mcp.BoxInitTimeout (identitySessionPool's withFirstStart), so its worst case under serve is
// the larger of the two. It is one attempt because withFirstStart detaches each attempt's start:
// a retry begun at 14 s would get a fresh 30 s.
func bootMountBudget(lateMount bool) (time.Duration, mcptools.MountRetryPolicy) {
	if lateMount {
		return requestMountTimeout, mcptools.MountRetryPolicy{Attempts: 1}
	}
	return mcpMountTimeout(), mcpMountRetryPolicy()
}

// mcpMountTimeout resolves the per-server bounded handshake deadline (D-06):
// AURA_MCP_MOUNT_TIMEOUT overrides the default 10s. This bounds ONE server's whole
// MountWithRetry budget (every attempt + backoff), not one attempt individually —
// mirrors mcpMountRetryPolicy's env-override style / envutil.IntDefault.
func mcpMountTimeout() time.Duration {
	return time.Duration(envutil.IntDefault("AURA_MCP_MOUNT_TIMEOUT", defaultMCPMountTimeout)) * time.Second
}

// mcpShutdownTimeout resolves the aggregate shutdown deadline (D-11):
// AURA_MCP_SHUTDOWN_TIMEOUT overrides the default 5s. This bounds the WHOLE
// closeMCPServers fan-out, not any one closer — the existing per-transport
// closeWaitTimeout/httpCloseTimeout 5s constants are unrelated and unchanged.
func mcpShutdownTimeout() time.Duration {
	return time.Duration(envutil.IntDefault("AURA_MCP_SHUTDOWN_TIMEOUT", defaultMCPShutdownSecs)) * time.Second
}

// mcpMountRetryPolicy resolves the boot-time MCP mount retry budget. AURA_MCP_MOUNT_RETRY_ATTEMPTS
// overrides the attempt count (1 disables retry, restoring the single-shot fail-soft behavior); the
// backoff bounds use fixed defaults (1s base, 5s cap → ~17s worst-case budget for the default 6
// attempts), spent only when a server is transiently unreachable at boot.
func mcpMountRetryPolicy() mcptools.MountRetryPolicy {
	policy := mcptools.MountRetryPolicy{
		Attempts:  defaultMCPMountAttempts,
		BaseDelay: defaultMCPMountBaseDelay,
		MaxDelay:  defaultMCPMountMaxDelay,
	}
	if v := strings.TrimSpace(os.Getenv("AURA_MCP_MOUNT_RETRY_ATTEMPTS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 {
			policy.Attempts = n
		}
	}
	return policy
}

// closeMCPServers fans out every closer concurrently under ONE aggregate
// AURA_MCP_SHUTDOWN_TIMEOUT deadline (D-11), so total shutdown wall-clock is
// bounded regardless of server count — NOT sequential N×5s. A closer that is still
// running when the aggregate deadline fires is abandoned (logged, not waited on);
// it finishes on its own already-bounded per-transport closeWaitTimeout/
// httpCloseTimeout (5s, unchanged by this function). Zero closers returns
// immediately with no goroutine spun up.
func closeMCPServers(closers []func() error) error {
	if len(closers) == 0 {
		return nil
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), mcpShutdownTimeout())
	defer cancel()

	var g errgroup.Group
	for _, v := range slices.Backward(closers) {
		g.Go(v)
	}
	done := make(chan error, 1)
	go func() { done <- g.Wait() }()

	select {
	case err := <-done:
		return err
	case <-shutdownCtx.Done():
		slog.Warn("mcp shutdown aggregate deadline elapsed; abandoning stragglers",
			"timeout", mcpShutdownTimeout().String(), "servers", len(closers))
		return fmt.Errorf("mcp shutdown: %w", shutdownCtx.Err())
	}
}
