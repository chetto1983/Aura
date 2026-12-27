package main

// serve_modules.go joins the module gate (internal/modules) to what it governs: the MCP mounts,
// the module's containers and the cockpit's routes. Every one of them asks moduleGate, and none
// keeps an answer of its own.

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/localsidecars"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/modules"
)

// moduleGate is this process's one gate, over the pool the MCP registry reads through. It is a
// var so a test can put a row of its own behind it.
var moduleGate = modules.NewGate(processInstallation{}, modules.LicenceKey, time.Now)

type processInstallation struct{}

// Installation opens the shared pool without ctx's deadline: mcpDB runs once and keeps its error,
// so a gate read that timed out during the first open would cost the process its registry too.
func (processInstallation) Installation(ctx context.Context) (modules.Row, error) {
	pool, _, err := mcpDB(context.WithoutCancel(ctx))
	if err != nil {
		return modules.Row{}, err
	}
	return modules.NewStore(pool).Installation(ctx)
}

// dropModulesOff removes from servers every one whose recipe belongs to a module that is off. It
// goes by the recipe and not by the name, so a row an operator added or enabled does not bring a
// module back.
func dropModulesOff(ctx context.Context, servers map[string]mcp.ManagedServer) {
	maps.DeleteFunc(servers, func(_ string, server mcp.ManagedServer) bool {
		return moduleGate.RecipeOff(ctx, server.Source)
	})
}

// skillHidden is skills.Config.Hidden for every loader this binary builds.
func skillHidden(name string) bool { return moduleGate.SkillOff(context.Background(), name) }

// managedSidecars are the containers the loop stops and starts: the speech ones and every module's.
func managedSidecars() []localsidecars.Sidecar {
	out := localsidecars.DefaultSidecars()
	for _, m := range modules.All() {
		for i, container := range m.Containers {
			sidecar := localsidecars.Sidecar{Name: container, Backend: localsidecars.Backend(m.Name)}
			if i > 0 {
				sidecar.After = m.Containers[0]
			}
			out = append(out, sidecar)
		}
	}
	return out
}

// withModulesWanted adds the modules to what base wants: a module's containers run while it is on.
func withModulesWanted(base localsidecars.WantedFunc) localsidecars.WantedFunc {
	return func(ctx context.Context) map[localsidecars.Backend]bool {
		wanted := base(ctx)
		for _, m := range modules.All() {
			wanted[localsidecars.Backend(m.Name)] = moduleGate.On(ctx, m.Name)
		}
		return wanted
	}
}

// moduleSwitch is agui.ModuleSwitch over the running daemon.
type moduleSwitch struct {
	store moduleStore
	live  *liveMCPMount
	// loop is nil in a native process, which leaves the containers alone.
	loop *localsidecars.Loop
	// applying makes two switches take turns, so what is mounted ends as the row does. applied is
	// what each module was last made to be, and belongs to who holds it.
	applying sync.Mutex
	applied  map[string]bool
}

// moduleStore is modules.Store's two writes.
type moduleStore interface {
	SetOff(ctx context.Context, name string, off bool, by string) error
	SetLicence(ctx context.Context, text, by string) error
}

// moduleFollowInterval is how soon a trial or a licence that ends takes its module's tools away.
const moduleFollowInterval = time.Minute

func wireModules(ctx context.Context, server *agui.Server, chat *chatEnv, live *liveMCPMount, loop *localsidecars.Loop) {
	if chat.pool == nil {
		return
	}
	sw := newModuleSwitch(ctx, modules.NewStore(chat.pool), live, loop)
	server.SetModules(sw)
	go sw.follow(ctx, moduleFollowInterval)
}

// newModuleSwitch takes the modules as they are now for applied: the boot mounted them so.
func newModuleSwitch(ctx context.Context, store moduleStore, live *liveMCPMount, loop *localsidecars.Loop) *moduleSwitch {
	sw := &moduleSwitch{store: store, live: live, loop: loop, applied: map[string]bool{}}
	for _, m := range modules.All() {
		sw.applied[m.Name] = moduleGate.On(ctx, m.Name)
	}
	return sw
}

// follow applies what changes with nobody switching anything: a trial or a licence that ends.
func (s *moduleSwitch) follow(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.applyChanges(ctx)
		}
	}
}

func (s *moduleSwitch) On(ctx context.Context, name string) bool { return moduleGate.On(ctx, name) }

func (s *moduleSwitch) Names(ctx context.Context) []string { return moduleGate.Names(ctx) }

func (s *moduleSwitch) Installation(ctx context.Context) (agui.ModulesPage, error) {
	installation, err := moduleGate.Installation(ctx)
	if err != nil {
		return agui.ModulesPage{}, err
	}
	states := map[string]string{}
	for _, st := range s.loop.Snapshot() {
		states[st.Name] = st.State
		if st.Wanted && st.State == localsidecars.StateStopped {
			// The loop started it once and it stopped again: nothing starts it before Aura restarts.
			states[st.Name] = localsidecars.StateStartFailed
		}
	}
	page := agui.ModulesPage{Installation: installation.ID, Customer: installation.Customer}
	for _, st := range installation.Modules {
		status := agui.ModuleStatus{
			Name: st.Name, On: st.On, Allowed: st.Allowed, Reason: string(st.Reason), State: localsidecars.StateUnknown,
		}
		if !st.Until.IsZero() {
			status.Until = &st.Until
		}
		if m, ok := modules.ByName(st.Name); ok && states[m.Containers[0]] != "" {
			status.State = states[m.Containers[0]]
		}
		page.Modules = append(page.Modules, status)
	}
	return page, nil
}

// Switch stores the change, then makes the tools and the containers follow it.
func (s *moduleSwitch) Switch(ctx context.Context, name string, on bool, by string) error {
	if on {
		installation, err := moduleGate.Installation(ctx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(installation.Modules, func(st modules.State) bool { return st.Name == name && !st.Allowed }) {
			return modules.ErrNotAllowed
		}
	}
	if err := s.store.SetOff(ctx, name, !on, by); err != nil {
		return err
	}
	slog.Info("modules: switched", "module", name, "on", on, "by", by)
	// The change is stored: a browser that leaves now must not leave half of it applied.
	s.applyChanges(context.WithoutCancel(ctx))
	return nil
}

// SetLicence stores a licence the gate accepts, and turns on what it adds.
func (s *moduleSwitch) SetLicence(ctx context.Context, text, by string) error {
	if err := moduleGate.Accept(ctx, text); err != nil {
		return err
	}
	if err := s.store.SetLicence(ctx, text, by); err != nil {
		return err
	}
	slog.Info("modules: licence replaced", "by", by)
	s.applyChanges(context.WithoutCancel(ctx))
	return nil
}

// applyChanges follows the row as it is now, not the request that led here: of two switches
// seconds apart, the later one may have been stored while the earlier was being applied.
func (s *moduleSwitch) applyChanges(ctx context.Context) {
	s.applying.Lock()
	defer s.applying.Unlock()
	for _, m := range modules.All() {
		if on := moduleGate.On(ctx, m.Name); on != s.applied[m.Name] {
			s.apply(ctx, m.Name, on)
			s.applied[m.Name] = on
		}
	}
}

// applyTimeout bounds the reads and the grants of one change: a database that hangs after the
// switch was stored must not hold the next one.
const applyTimeout = 30 * time.Second

// apply runs with applying held.
func (s *moduleSwitch) apply(ctx context.Context, name string, on bool) {
	ctx, cancel := context.WithTimeout(ctx, applyTimeout)
	defer cancel()
	slog.Info("modules: applying", "module", name, "on", on)
	servers := moduleServers(ctx, name)
	if on {
		// The grant keeper renews only what is mounted, so a module off for longer than a token
		// lives comes back with expired ones.
		s.live.renewFirstPartyGrant(ctx)
	}
	for _, server := range servers {
		if on {
			// The container has just been asked to start: the late mount waits for it.
			s.live.mountSoon(ctx, server)
		} else {
			s.live.Unmount(server)
		}
	}
	s.loop.Nudge()
}

// moduleServers names the MCP servers of a module: its recipe under its own name, and any row an
// operator made from that recipe under another.
func moduleServers(ctx context.Context, name string) []string {
	module, ok := modules.ByName(name)
	if !ok {
		return nil
	}
	names := []string{}
	if recipe, found := mcpmanager.LookupCatalog(name); found && recipe.Server.Source == module.Recipe {
		names = append(names, name)
	}
	doc, err := loadManagedMCPConfigContext(ctx)
	if err != nil {
		slog.Warn("modules: could not read the MCP registry; only the module's own server follows the switch",
			"module", name, "err", err)
		return names
	}
	for server, row := range doc.MCPServers {
		if row.Source == module.Recipe && server != name {
			names = append(names, server)
		}
	}
	return names
}
