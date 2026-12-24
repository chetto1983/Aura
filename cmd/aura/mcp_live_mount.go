package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/mcpoauth"
	"github.com/chetto1983/aura/internal/redact"
)

// liveMCPMount owns post-listener OAuth mounting. The mounted host exposes one shared tool
// schema while mcptools keeps a separate authenticated session for each calling identity.
type liveMCPMount struct {
	reg        *tools.Registry
	handles    *runtimeToolHandles
	strict     bool
	processCtx context.Context
	// open is mcptools.MountManagedServerWithOptions; a test swaps in a fake sidecar.
	open managedMountFunc
	// ownerContext binds the identity whose grant a late attempt mounts with (resolveMCPOwner).
	ownerContext func(ctx context.Context, name string, server mcp.ManagedServer) (context.Context, error)
	// sleep waits between late attempts; a test drives it by hand.
	sleep      func(ctx context.Context, d time.Duration) error
	reconnects mcptools.ReconnectCounter
	// lateCtx ends every late mount's wait and attempt: Close cancels it, and so does the
	// end of the process.
	lateCtx  context.Context
	stopLate context.CancelFunc

	mu sync.Mutex
	// serverLocks serialize the mounts of one server, so an operator's mount and a late
	// attempt never open two sessions of it.
	serverLocks map[string]*sync.Mutex
	retrying    map[string]struct{}
	// inflight cancels the handshake running under each server's lock, so an Unmount does not
	// wait out a mount of the server it is dropping.
	inflight map[string]context.CancelFunc
	closers  map[string]func() error
	hosts    map[string]*mcptools.MountedServer
	owners   map[string]string
	closed   bool
	wg       sync.WaitGroup
	// grants renews every person's first-party grants before a request-driven mount; nil-safe.
	grants *firstPartyGrantKeeper
}

type managedMountFunc func(processCtx, handshakeCtx context.Context, reg *tools.Registry, name string, server mcp.ManagedServer, opts mcptools.MountOptions) (func() error, []string, *mcptools.MountedServer, error)

type deferOAuthMountsContextKey struct{}

func deferOAuthMountsUntilListener(ctx context.Context) context.Context {
	return context.WithValue(ctx, deferOAuthMountsContextKey{}, true)
}

func newLiveMCPMount(processCtx context.Context, chat *chatEnv) *liveMCPMount {
	m := newLiveMount(processCtx, chat.reg, &chat.toolHandles, func(ctx context.Context, name string, server mcp.ManagedServer) (context.Context, error) {
		return resolveMCPOwner(ctx, chat.cfg, chat.pool, name, server)
	})
	m.strict = chat.cfg.Profile.Strict()
	return m
}

func newLiveMount(processCtx context.Context, reg *tools.Registry, handles *runtimeToolHandles, ownerContext func(context.Context, string, mcp.ManagedServer) (context.Context, error)) *liveMCPMount {
	lateCtx, stopLate := context.WithCancel(processCtx)
	return &liveMCPMount{
		reg:          reg,
		handles:      handles,
		processCtx:   processCtx,
		open:         mcptools.MountManagedServerWithOptions,
		ownerContext: ownerContext,
		sleep:        sleepContext,
		reconnects:   mcptools.ProcessReconnects(),
		lateCtx:      lateCtx,
		stopLate:     stopLate,
		serverLocks:  map[string]*sync.Mutex{},
		retrying:     map[string]struct{}{},
		inflight:     map[string]context.CancelFunc{},
		closers:      map[string]func() error{},
		hosts:        map[string]*mcptools.MountedServer{},
		owners:       map[string]string{},
	}
}

func deferredOAuthMount(server mcp.ManagedServer) bool {
	settings, err := mcp.OAuthSettingsFromEnv(server.Env)
	return err == nil && mcp.UsesOAuth(server, settings)
}

func shouldDeferOAuthMount(ctx context.Context, server mcp.ManagedServer) bool {
	deferUntilListener, _ := ctx.Value(deferOAuthMountsContextKey{}).(bool)
	return deferUntilListener && deferredOAuthMount(server)
}

// StartReconnect mounts stored OAuth grants without delaying daemon startup.
func (m *liveMCPMount) StartReconnect(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool) {
	if m == nil || pool == nil {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		_, policies, err := mcpRuntimeSet()
		if err != nil {
			slog.Warn("mcp oauth: load deferred mounts", "err", err)
			return
		}
		names := deferredOAuthMountNames(policies)
		for _, name := range names {
			ownerCtx := mcpOwnerContext(ctx, cfg, pool, name, policies[name])
			if identityctx.IdentityID(ownerCtx) == "" {
				// SAY SO. This skip used to be a bare `continue`, and mcpOwnerContext's
				// own ErrNoGrant branch is deliberately silent too, so a server that
				// never mounted produced no line at all -- not "mounted", not "mount
				// failed", nothing. On 2026-08-31 that cost a live afternoon: memory was
				// absent from the registry, the daemon sat unhealthy on "required memory
				// capability is not mounted", and the only evidence of WHY was in the
				// conversation rows, where the agent had asked tool_search for
				// memory_recall three times and been told it is not a registered tool.
				// A capability silently missing from the manifest is the one failure the
				// model cannot route around, so it costs one WARN.
				slog.Warn("mcp oauth: no grant owner resolved — server NOT mounted, its tools are absent from the agent registry",
					"server", redact.Line(name))
				continue
			}
			if m.mount(ownerCtx, name, policies[name], mcpMountRetryPolicy(), mcpMountTimeout()) != nil {
				m.scheduleLateMount(ctx, name)
			}
		}
	}()
}

func deferredOAuthMountNames(policies map[string]mcp.ManagedServer) []string {
	names := make([]string, 0, len(policies))
	for name, server := range policies {
		if deferredOAuthMount(server) {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		firstI := mcpmanager.FirstPartyRecipe(policies[names[i]])
		firstJ := mcpmanager.FirstPartyRecipe(policies[names[j]])
		if firstI != firstJ {
			return firstI
		}
		return names[i] < names[j]
	})
	return names
}

// requestMountTimeout bounds MountNow's single handshake. Shotstack's hosted MCP needed more
// than 10 s on the VM to reach "not authorized yet" (every request ~1 s behind its gateway, and
// OAuth discovery takes several in a row), so 10 s reported a deadline instead (2026-09-23).
const requestMountTimeout = 15 * time.Second

// MountNow is Mount for a request that waits on it: an operator's install or enable. It tries
// once, within requestMountTimeout. The mount budget the environment sets (compose: 180 s, 40
// attempts) is for sidecars still starting at boot; spent inside an install request it held the
// response for three minutes after the row was saved (measured on the VM 2026-09-23), and a
// cockpit that stopped waiting never learnt the server existed. A server that is not up yet
// shows its failure on the board and mounts at the next boot or enable.
func (m *liveMCPMount) MountNow(ctx context.Context, name string, server mcp.ManagedServer) {
	m.renewFirstPartyGrant(ctx)
	_ = m.mount(ctx, name, server, mcptools.MountRetryPolicy{Attempts: 1}, requestMountTimeout)
}

// SetGrantKeeper hands the mounter the keeper of Aura's own sidecar grants. It is set after
// construction because the keeper needs the authorization server, which boots later.
func (m *liveMCPMount) SetGrantKeeper(keeper *firstPartyGrantKeeper) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.grants = keeper
}

// renewFirstPartyGrant brings every person's first-party grants up to date before a mount the
// operator waits on. The keeper renews only runnable servers, so a sidecar enabled after more
// than one token lifetime disabled would mount with an expired token, fail, and stay
// unmounted until the next restart. The registry is shared, so the enable is everyone's: a
// grant renewed for the caller alone left the others' calls refused until the keeper's next
// tick.
func (m *liveMCPMount) renewFirstPartyGrant(ctx context.Context) {
	if m == nil {
		return
	}
	m.mu.Lock()
	keeper := m.grants
	m.mu.Unlock()
	if err := keeper.EnsureNow(ctx); err != nil {
		slog.Warn("mcp oauth: could not renew the first-party grants before a mount", "err", err)
	}
}

// Mount brings a server's tools into the live registry, replacing any earlier mount of the
// same server, under the boot mount budget: it runs where nothing waits on it (boot, and the
// mount that follows a completed authorization).
//
// ctx is the caller's, and it is used for the handshake only: the session itself must
// outlive the request that triggered the mount, so the process context is what the
// transport is given. That is the same split boot makes between handshakeCtx and ctx.
func (m *liveMCPMount) Mount(ctx context.Context, name string, server mcp.ManagedServer) {
	_ = m.mount(ctx, name, server, mcpMountRetryPolicy(), mcpMountTimeout())
}

var errLiveMountClosed = errors.New("mcp live mount is closed")

// mount replaces any earlier mount of name with a fresh one and reports why it did not mount.
func (m *liveMCPMount) mount(ctx context.Context, name string, server mcp.ManagedServer, policy mcptools.MountRetryPolicy, timeout time.Duration) error {
	if m == nil || m.reg == nil {
		return errLiveMountClosed
	}
	lock := m.serverLock(name)
	lock.Lock()
	defer lock.Unlock()
	return m.mountHeld(ctx, name, server, policy, timeout)
}

// mountHeld is mount's body, run under the server's lock.
func (m *liveMCPMount) mountHeld(ctx context.Context, name string, server mcp.ManagedServer, policy mcptools.MountRetryPolicy, timeout time.Duration) error {
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return errLiveMountClosed
	}
	m.unmountLocked(name)

	handshakeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	m.mu.Lock()
	m.inflight[name] = cancel
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.inflight, name)
		m.mu.Unlock()
	}()

	var host *mcptools.MountedServer
	mountOnce := func(attemptCtx context.Context) (func() error, []string, error) {
		closer, mounted, opened, err := m.open(m.processCtx, attemptCtx, m.reg, name, server, mcpMountOptions(ctx, m.strict, server, m.handles))
		if err == nil {
			host = opened
		}
		return closer, mounted, err
	}
	closer, mounted, err := mcptools.MountWithRetry(handshakeCtx, name, policy, mountOnce)
	if err != nil {
		slog.Warn("mcp live mount failed", "server", redact.Line(name), "err", err)
		return err
	}
	slog.Info("mcp live mounted", "server", redact.Line(name), "tools", len(mounted))

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		_ = closer()
		return errLiveMountClosed
	}
	m.closers[name] = closer
	m.hosts[name] = host
	if m.handles != nil {
		m.handles.MCPMounted.keep(name, host)
	}
	m.owners[name] = identityctx.IdentityID(ctx)
	if host != nil && mcp.IsSharedAdminGoverned(server) && m.handles != nil {
		m.handles.MemoryContext.setClient(host)
	}
	m.mu.Unlock()

	if host != nil && m.handles.MCPViews != nil && m.handles.MCPViews.HasServer(name) {
		m.handles.ViewCallers.Set(name, host)
	}
	return nil
}

// serverLock returns the lock every mount and unmount of name holds.
func (m *liveMCPMount) serverLock(name string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	lock, ok := m.serverLocks[name]
	if !ok {
		lock = &sync.Mutex{}
		m.serverLocks[name] = lock
	}
	return lock
}

// box is the launcher box-runtime servers start through, for a probe that must run where
// the mount does. Nil without a running registry or a sandbox.
func (m *liveMCPMount) box() mcp.BoxLauncher {
	if m == nil || m.handles == nil {
		return nil
	}
	return m.handles.MCPBox
}

func (m *liveMCPMount) Host(name string) *mcptools.MountedServer {
	host, _ := m.OwnedHost(name)
	return host
}

// OwnedHost returns the live schema host together with the identity whose grant opened
// its initial session. Host-level functional probes must reuse that subject: inventing a
// synthetic identity would ask the OAuth session pool to open a grant that cannot exist.
func (m *liveMCPMount) OwnedHost(name string) (*mcptools.MountedServer, string) {
	if m == nil {
		return nil, ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hosts[name], m.owners[name]
}

// Mounted reports whether this server's tools are in the registry right now — the live
// truth the board renders instead of guessing from the config.
func (m *liveMCPMount) Mounted(name string) bool {
	if m == nil || m.reg == nil {
		return false
	}
	return m.reg.HasPrefix(name + "__")
}

// Unmount drops a server's tools and closes its session. A server the operator disabled or
// removed must stop being offered to the model without waiting for a restart — the same
// staleness, in the other direction. A mount of it still in its handshake is cancelled
// rather than waited out: at boot that wait was up to AURA_MCP_MOUNT_TIMEOUT.
func (m *liveMCPMount) Unmount(name string) {
	if m == nil || m.reg == nil {
		return
	}
	m.mu.Lock()
	cancelMount := m.inflight[name]
	m.mu.Unlock()
	if cancelMount != nil {
		cancelMount()
	}
	lock := m.serverLock(name)
	lock.Lock()
	defer lock.Unlock()
	m.unmountLocked(name)
}

// Remove is Unmount for a server that is gone: the name it declared goes with it, so that
// another server under its name is not shown as it.
func (m *liveMCPMount) Remove(name string) {
	m.Unmount(name)
	if m != nil && m.handles != nil {
		m.handles.MCPMounted.forget(name)
	}
}

// unmountLocked runs under the server's lock.
func (m *liveMCPMount) unmountLocked(name string) {
	// The bridge namespaces every tool as <server>__<tool> and refuses to register over an
	// existing name, so a remount MUST clear the previous one first or it fails as a
	// collision with itself.
	if dropped := m.reg.Forget(name + "__"); dropped > 0 {
		slog.Info("mcp live unmounted", "server", redact.Line(name), "tools", dropped)
	}
	m.mu.Lock()
	closer := m.closers[name]
	host := m.hosts[name]
	delete(m.closers, name)
	delete(m.hosts, name)
	delete(m.owners, name)
	if m.handles != nil {
		m.handles.MemoryContext.clearClient(host)
	}
	m.mu.Unlock()
	if closer != nil {
		_ = closer()
	}
	if m.handles != nil {
		m.handles.ViewCallers.Delete(name)
	}
}

// Close prevents new mounts, ends the late mounts, joins them and the deferred reconnect, and
// closes every session created after boot, the late mounts' included. Boot-time MCP sessions
// remain owned by chatEnv.mcpClosers.
func (m *liveMCPMount) Close() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.stopLate()
	m.wg.Wait()

	m.mu.Lock()
	closers := make([]func() error, 0, len(m.closers))
	for name, closer := range m.closers {
		closers = append(closers, closer)
		if m.handles != nil {
			m.handles.MemoryContext.clearClient(m.hosts[name])
		}
	}
	m.closers = map[string]func() error{}
	m.hosts = map[string]*mcptools.MountedServer{}
	m.owners = map[string]string{}
	m.mu.Unlock()
	return closeMCPServers(closers)
}

// mcpOwnerContext binds an identity that authorized this server so the post-listener
// reconnect can discover its tool schema with a stored grant. A box-runtime server has no
// grant but needs a box to read its tools in, so it gets boxDiscoveryIdentity.
//
// It is a no-op for everything else: a server with no OAuth, a deployment with no pool or
// no secret, and a server nobody has authorized all return ctx unchanged. So is a lookup that
// fails, which boot and the deferred reconnect log and then treat as no owner.
func mcpOwnerContext(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, name string, server mcp.ManagedServer) context.Context {
	owned, err := resolveMCPOwner(ctx, cfg, pool, name, server)
	if err != nil {
		slog.Warn("mcp oauth: could not resolve the grant owner", "server", name, "err", err)
		return ctx
	}
	return owned
}

// resolveMCPOwner is mcpOwnerContext that reports a failed lookup instead, so the late mount
// can tell a Postgres outage, worth another try, from a server nobody has authorized.
func resolveMCPOwner(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, name string, server mcp.ManagedServer) (context.Context, error) {
	if mcp.IsBoxRuntime(server) {
		return identityctx.WithIdentityID(ctx, boxDiscoveryIdentity(ctx, pool)), nil
	}
	if pool == nil || strings.TrimSpace(cfg.AuthulaSecret) == "" {
		return ctx, nil
	}
	settings, err := mcp.OAuthSettingsFromEnv(server.Env)
	if err != nil || !mcp.UsesOAuth(server, settings) {
		return ctx, nil
	}
	store, err := mcpoauth.NewStore(pool, cfg.AuthulaSecret)
	if err != nil {
		return ctx, fmt.Errorf("open the grant store: %w", err)
	}

	identities, err := identity.New(pool).ListIdentities(ctx)
	if err != nil {
		return ctx, fmt.Errorf("list identities: %w", err)
	}
	candidates := make([]string, 0, len(identities))
	for _, id := range identities {
		if !id.Deactivated {
			candidates = append(candidates, id.ID)
		}
	}
	owner, err := mcpGrantOwner(ctx, store, name, server, candidates)
	if errors.Is(err, mcpoauth.ErrNoGrant) {
		return ctx, nil
	}
	if err != nil {
		return ctx, err
	}
	// Only the identity is bound here; the credentials come from runtimeMCPOAuth, which
	// every session-opening path shares. And the identity is bound only once an owner is
	// KNOWN: the grant store refuses an identity-less context by design, so a context
	// carrying somebody arbitrary — or a store handed out with nobody at all — turns every
	// internal sidecar's mount into "no identity on context". Measured 2026-08-24, when
	// calendar spent 40 retries on it for a server that has no authorization to do.
	slog.Info("mcp oauth: mounting with a stored grant", "server", name, "identity", owner)
	return identityctx.WithIdentityID(ctx, owner), nil
}

// mcpGrantOwnerStore is the grant store narrowed to the two owner lookups, so the
// first-party branch below is provable without a live Postgres.
type mcpGrantOwnerStore interface {
	OwnerOf(ctx context.Context, serverName string, candidates []string) (string, error)
	OwnersOf(ctx context.Context, serverName string, candidates []string) ([]string, error)
}

// mcpGrantOwner picks the identity whose stored grant opens this server's process-wide
// mount.
//
// For anything Aura does not own, that identity must be unique: OwnerOf refuses two
// owners rather than hand one person's tools the other person's token.
//
// For Aura's OWN sidecars every identity is meant to hold a grant — the token subject IS
// the memory/mail/WhatsApp tenant — and the boot mount only reads the tool SCHEMA,
// which is the same for all of them. Each caller's tools then run on that caller's own
// session (identitySessionPool), and IdentityBindingMiddleware rejects a call arriving on
// somebody else's. So the pick here is deliberately the FIRST candidate: ListIdentities
// orders by created_at, so it is the deployment's oldest identity, and it is stable
// across boots. Without this, enrolling a second person would silently unmount memory,
// mail and WhatsApp for everyone — the same "not mounted" failure this whole path
// exists to prevent.
func mcpGrantOwner(ctx context.Context, store mcpGrantOwnerStore, name string, server mcp.ManagedServer, candidates []string) (string, error) {
	if !mcpmanager.FirstPartyRecipe(server) {
		return store.OwnerOf(ctx, name, candidates)
	}
	owners, err := store.OwnersOf(ctx, name, candidates)
	if err != nil {
		return "", err
	}
	return owners[0], nil
}

// boxDiscoveryIdentity picks the box a box-runtime server's tools are listed in at mount. The
// tool list comes from the box image and is the same in every box; the operator's box is used
// so no box is created for nobody in particular. Each identity's calls still start their own
// process in their own box. A multi-user deployment has no single operator and uses the first
// active identity; without a database, the router's own no-principal identity.
func boxDiscoveryIdentity(ctx context.Context, pool *pgxpool.Pool) string {
	if pool == nil {
		return identityctx.LocalOperatorIdentity
	}
	if id, err := identityctx.OperatorIdentity(ctx, pool); err == nil {
		return id
	}
	identities, err := identity.New(pool).ListIdentities(ctx)
	if err == nil {
		for _, id := range identities {
			if !id.Deactivated {
				return id.ID
			}
		}
	}
	return identityctx.LocalOperatorIdentity
}
