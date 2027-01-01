package main

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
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
	// ownerContext binds the identity a deferred or late mount runs as (resolveMCPOwner).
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
	retrying    map[string]bool
	// lateWakes ends the wait of the late mount asleep under each name (mountSoon).
	lateWakes map[string]context.CancelFunc
	// inflight cancels the handshake running under each server's lock, so an Unmount does not
	// wait out a mount of the server it is dropping.
	inflight map[string]context.CancelFunc
	closers  map[string]func() error
	hosts    map[string]*mcptools.MountedServer
	owners   map[string]string
	closed   bool
	// reconnecting counts the StartReconnect passes still running.
	reconnecting int
	wg           sync.WaitGroup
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
		retrying:     map[string]bool{},
		lateWakes:    map[string]context.CancelFunc{},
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

// StartReconnect mounts the servers boot deferred, without delaying daemon startup.
func (m *liveMCPMount) StartReconnect(ctx context.Context, pool *pgxpool.Pool) {
	if m == nil || pool == nil {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.reconnecting++
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		defer func() {
			m.mu.Lock()
			m.reconnecting--
			m.mu.Unlock()
		}()
		_, policies, err := mcpRuntimeSet()
		if err != nil {
			slog.Warn("mcp oauth: load deferred mounts", "err", err)
			return
		}
		m.mountDeferred(ctx, policies)
	}()
}

// mountsAtOnce bounds the deferred mounts under way at the same time.
const mountsAtOnce = 4

// mountDeferred mounts Aura's own sidecars, then everybody else's servers, each group side by side:
// one after the other, a server that is off held back all those behind it for its whole timeout
// (21 s for the third of three, 2027-01-01). Aura's own go first because the always-loaded places
// are given in the order servers mount (grantLoadedSlot), and memory must find one.
func (m *liveMCPMount) mountDeferred(ctx context.Context, policies map[string]mcp.ManagedServer) {
	own, others := deferredOAuthMountNames(policies)
	for _, names := range [][]string{own, others} {
		var group errgroup.Group
		group.SetLimit(mountsAtOnce)
		for _, name := range names {
			group.Go(func() error {
				m.mountDeferredOne(ctx, name, policies[name])
				return nil
			})
		}
		_ = group.Wait()
	}
}

func (m *liveMCPMount) mountDeferredOne(ctx context.Context, name string, server mcp.ManagedServer) {
	ownerCtx, err := m.ownerContext(ctx, name, server)
	if err != nil {
		slog.Warn("mcp oauth: could not resolve the grant owner", "server", redact.Line(name), "err", err)
		ownerCtx = ctx
	}
	if identityctx.IdentityID(ownerCtx) == "" {
		// SAY SO. This skip used to be a bare `continue`, and resolveMCPOwner is silent
		// about a missing grant too, so a server that never mounted produced no line at
		// all -- not "mounted", not "mount failed", nothing. On 2026-08-31 that cost a
		// live afternoon: memory was absent from the registry, the daemon sat unhealthy
		// on "required memory capability is not mounted", and the only evidence of WHY
		// was in the conversation rows, where the agent had asked tool_search for
		// memory_recall three times and been told it is not a registered tool.
		// A capability silently missing from the manifest is the one failure the
		// model cannot route around, so it costs one WARN.
		slog.Warn("mcp oauth: no grant owner resolved — server NOT mounted, its tools are absent from the agent registry",
			"server", redact.Line(name))
		return
	}
	policy, timeout := mcpMountRetryPolicy(), mcpMountTimeout()
	if mountsWithoutGrant(ownerCtx) {
		policy, timeout = mcptools.MountRetryPolicy{Attempts: 1}, requestMountTimeout
	}
	if err := m.mountFresh(ownerCtx, name, policy, timeout); err != nil && !lateMountEnds(err) {
		m.scheduleLateMount(ctx, name)
	}
}

// mountFresh is mount with the configuration read again under the server's lock. A disable writes
// the registry, then unmounts under that lock: one that landed since the caller's own read found
// nothing to unmount. Close ends the read, so a hung Postgres never holds it.
func (m *liveMCPMount) mountFresh(ctx context.Context, name string, policy mcptools.MountRetryPolicy, timeout time.Duration) error {
	lock := m.serverLock(name)
	lock.Lock()
	defer lock.Unlock()
	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(m.lateCtx, cancel)()
	server, err := m.lateMountTarget(readCtx, name)
	if err != nil {
		return err
	}
	return m.mountHeld(ctx, name, server, policy, timeout)
}

// deferredOAuthMountNames lists the servers boot deferred: Aura's own sidecars, and the others.
func deferredOAuthMountNames(policies map[string]mcp.ManagedServer) (own, others []string) {
	for name, server := range policies {
		switch {
		case !deferredOAuthMount(server):
		case mcpmanager.FirstPartyRecipe(server):
			own = append(own, name)
		default:
			others = append(others, name)
		}
	}
	slices.Sort(own)
	slices.Sort(others)
	return own, others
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

// Authorized gives the server the account the person on ctx has just linked. A server mounted with
// somebody else's account stays mounted, and only the sessions of this person are opened again: a
// fresh mount ended the calls the others had under way (2027-01-01). Any other is mounted, by this
// account: one not up yet, one mounted with nobody's, whose tool list may have been the public one,
// and one mounted with this person's own.
func (m *liveMCPMount) Authorized(ctx context.Context, name string, server mcp.ManagedServer) {
	if host, owner := m.OwnedHost(name); host != nil && owner != identityctx.IdentityID(ctx) && holdsGrant(ctx, owner, name, server) {
		host.DropIdentity(identityctx.IdentityID(ctx))
		return
	}
	m.Mount(ctx, name, server)
}

func holdsGrant(ctx context.Context, person, name string, server mcp.ManagedServer) bool {
	ctx = identityctx.WithIdentityID(ctx, person)
	store := runtimeMCPOAuth(ctx).Store
	if store == nil {
		return false
	}
	grant, err := store.Load(ctx, name)
	return err == nil && grant.RefusedAt.IsZero() && grant.For(server.URL)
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
	// Enabling the server on the board, or authorizing it, mounts the row it was given without
	// asking the runtime set.
	if moduleGate.RecipeOff(ctx, server.Source) {
		slog.Info("mcp live mount: its module is off", "server", redact.Line(name))
		return errLateMountDisabled
	}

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
	if mountsWithoutGrant(ctx) && errors.Is(err, mcp.ErrOAuthAuthorizationRequired) {
		slog.Warn("mcp live mount: the server refused Aura without an account or a valid key — NOT mounted until somebody connects one",
			"server", redact.Line(name))
		return errLateMountNoOwner
	}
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
	return m.reg.HasPrefix(mcptools.NamePrefix(name))
}

// Mounting reports whether a mount of this server is under way or still to come.
func (m *liveMCPMount) Mounting(name string) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, inHandshake := m.inflight[name]
	_, retrying := m.retrying[name]
	return inHandshake || retrying || m.reconnecting > 0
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
	if dropped := m.reg.Forget(mcptools.NamePrefix(name)); dropped > 0 {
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
