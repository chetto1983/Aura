package main

// serve_modules.go joins the module gate (internal/modules) to what it governs: the MCP mounts,
// the module's containers and the cockpit's routes. Every one of them asks moduleGate, and none
// keeps an answer of its own.

import (
	"context"
	"log/slog"
	"sync"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/localsidecars"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/modules"
)

// moduleGate is this process's one gate, over the pool the MCP registry reads through. It is a
// var so a test can put a row of its own behind it.
var moduleGate = modules.NewGate(processInstallation{})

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

// dropModulesOff removes from servers every one whose recipe belongs to a module that is off, and
// returns their names. It goes by the recipe and not by the name, so a row an operator added or
// enabled does not bring a module back.
func dropModulesOff(ctx context.Context, servers map[string]mcp.ManagedServer) []string {
	var dropped []string
	for name, server := range servers {
		if moduleGate.RecipeOff(ctx, server.Source) {
			delete(servers, name)
			dropped = append(dropped, name)
		}
	}
	return dropped
}

// skillHidden is skills.Config.Hidden for every loader this binary builds.
func skillHidden(name string) bool { return moduleGate.SkillOff(context.Background(), name) }

// managedSidecars are the containers the loop stops and starts: the speech ones and every module's.
func managedSidecars() []localsidecars.Sidecar {
	out := localsidecars.DefaultSidecars()
	for _, m := range modules.All() {
		for _, container := range m.Containers {
			out = append(out, localsidecars.Sidecar{Name: container, Backend: localsidecars.Backend(m.Name)})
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
	setOff func(ctx context.Context, name string, off bool, by string) error
	live   *liveMCPMount
	// loop is nil in a native process, which leaves the containers alone.
	loop *localsidecars.Loop
	// applying makes two switches take turns, so what is mounted ends as the row does.
	applying sync.Mutex
}

func wireModules(server *agui.Server, chat *chatEnv, live *liveMCPMount, loop *localsidecars.Loop) {
	if chat.pool == nil {
		return
	}
	server.SetModules(&moduleSwitch{setOff: modules.NewStore(chat.pool).SetOff, live: live, loop: loop})
}

func (s *moduleSwitch) On(ctx context.Context, name string) bool { return moduleGate.On(ctx, name) }

func (s *moduleSwitch) Names(ctx context.Context) []string { return moduleGate.Names(ctx) }

func (s *moduleSwitch) Modules(ctx context.Context) []agui.ModuleStatus {
	states := map[string]string{}
	for _, st := range s.loop.Snapshot() {
		states[st.Name] = st.State
	}
	out := make([]agui.ModuleStatus, 0, len(modules.All()))
	for _, m := range modules.All() {
		state, known := states[m.Containers[0]]
		if !known {
			state = localsidecars.StateUnknown
		}
		out = append(out, agui.ModuleStatus{Name: m.Name, On: moduleGate.On(ctx, m.Name), State: state})
	}
	return out
}

// Switch stores the change, then makes the tools and the containers follow it.
func (s *moduleSwitch) Switch(ctx context.Context, name string, on bool, by string) error {
	if err := s.setOff(ctx, name, !on, by); err != nil {
		return err
	}
	slog.Info("modules: switched", "module", name, "on", on, "by", by)
	// The change is stored: a browser that leaves now must not leave half of it applied.
	s.apply(context.WithoutCancel(ctx), name)
	return nil
}

// apply follows the row as it is now, not the request that led here: of two switches seconds
// apart, the later one may have been stored while the earlier was being applied.
func (s *moduleSwitch) apply(ctx context.Context, name string) {
	s.applying.Lock()
	defer s.applying.Unlock()
	on := moduleGate.On(ctx, name)
	servers := moduleServers(ctx, name)
	if on {
		// The grant keeper renews only what is mounted, so a module off for longer than a token
		// lives comes back with expired ones.
		s.live.renewFirstPartyGrant(ctx)
	}
	for _, server := range servers {
		if on {
			// The container has just been asked to start: the late mount waits for it.
			s.live.scheduleLateMount(ctx, server)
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
