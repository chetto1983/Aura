package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/localsidecars"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/modules"
	"github.com/chetto1983/aura/internal/skills"
)

// moduleRow is an installation's row held in memory.
type moduleRow struct {
	mu      sync.Mutex
	off     []string
	created time.Time
	licence string
	err     error
}

const testInstallation = "3f0c8a52-6a0e-4d61-9d8e-0d6a4f1f7b11"

func (r *moduleRow) Installation(context.Context) (modules.Row, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return modules.Row{
		InstallationID: testInstallation, CreatedAt: r.created, Licence: r.licence, Off: slices.Clone(r.off),
	}, r.err
}

func (r *moduleRow) SetOff(_ context.Context, name string, off bool, _ string) error {
	if _, ok := modules.ByName(name); !ok {
		return modules.ErrUnknown
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.off = slices.DeleteFunc(r.off, func(n string) bool { return n == name })
	if off {
		r.off = append(r.off, name)
	}
	return nil
}

func (r *moduleRow) SetLicence(_ context.Context, text, _ string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.licence = text
	return nil
}

func (r *moduleRow) set(change func(*moduleRow)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change(r)
}

// withModulesOff puts a row of the test's own, on its first day of trial, behind the gate.
func withModulesOff(t *testing.T, names ...string) *moduleRow {
	t.Helper()
	row, prev := &moduleRow{off: names, created: time.Now()}, moduleGate
	moduleGate = modules.NewGate(row, modules.LicenceKey, time.Now)
	t.Cleanup(func() { moduleGate = prev })
	return row
}

func crmServer(t *testing.T) mcp.ManagedServer {
	t.Helper()
	recipe, ok := mcpmanager.LookupCatalog(mcpmanager.CRMServerName)
	if !ok {
		t.Fatal("no crm recipe")
	}
	return recipe.Server
}

// An operator's own row wins over a default, never over a module that is off: `aura mcp enable
// crm` and the MCP board write exactly these rows.
func TestRuntimeSetDropsAModuleThatIsOff(t *testing.T) {
	enabled := crmServer(t)
	yes := true
	enabled.Enabled = &yes
	for name, rows := range map[string]map[string]mcp.ManagedServer{
		"default-on":                  {},
		"an explicit row":             {"crm": enabled},
		"the recipe under other name": {"clienti": enabled},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("AURA_IN_CONTAINER", "1")
			withMemoryMCPRegistry(t)
			seedMCPRegistry(t, mcp.ManagedConfig{Version: mcp.ManagedConfigVersion, MCPServers: rows})
			row := withModulesOff(t)
			crm := func() (found []string) {
				_, policies, err := mcpRuntimeSet()
				if err != nil {
					t.Fatal(err)
				}
				for name, server := range policies {
					if server.Source == mcp.SourceRecipeCRM {
						found = append(found, name)
					}
				}
				if _, ok := policies["memory"]; !ok {
					t.Fatal("the switch took every server away")
				}
				return found
			}
			if got := crm(); len(got) != 1 {
				t.Fatalf("while on, crm servers = %v, want one", got)
			}
			_ = row.SetOff(t.Context(), modules.CRM, true, "")
			if got := crm(); len(got) != 0 {
				t.Fatalf("while off, crm servers = %v", got)
			}
			board, err := governanceMCPBoardConfig()
			if err != nil {
				t.Fatal(err)
			}
			for name, server := range board.MCPServers {
				if server.Source == mcp.SourceRecipeCRM {
					t.Fatalf("the MCP board still lists %q, whose module is off", name)
				}
			}
		})
	}
}

// The board's Enable and a finished authorization hand the live mount a server directly.
func TestLiveMountRefusesAModuleThatIsOff(t *testing.T) {
	withModulesOff(t, modules.CRM)
	live := newTestLiveMount()
	t.Cleanup(func() { _ = live.Close() })
	opened := 0
	live.open = func(context.Context, context.Context, *tools.Registry, string, mcp.ManagedServer, mcptools.MountOptions) (func() error, []string, *mcptools.MountedServer, error) {
		opened++
		return func() error { return nil }, nil, nil, nil
	}
	live.MountNow(t.Context(), "crm", crmServer(t))
	live.Mount(t.Context(), "crm", crmServer(t))
	if opened != 0 {
		t.Fatalf("a module that is off was opened %d times", opened)
	}
}

func TestModuleContainersFollowTheSwitch(t *testing.T) {
	row := withModulesOff(t)
	speech := func(context.Context) map[localsidecars.Backend]bool {
		return map[localsidecars.Backend]bool{localsidecars.STT: true}
	}
	wanted := withModulesWanted(speech)
	if got := wanted(t.Context()); !got["crm"] || !got[localsidecars.STT] {
		t.Fatalf("wanted = %v, want the module and the speech", got)
	}
	_ = row.SetOff(t.Context(), modules.CRM, true, "")
	if got := wanted(t.Context()); got["crm"] || !got[localsidecars.STT] {
		t.Fatalf("with the module off, wanted = %v", got)
	}
	row.off, row.err = nil, errors.New("connection refused")
	if wanted(t.Context())["crm"] {
		t.Fatal("an unreadable row started a module that was off")
	}
}

// Postgres restarting must not stop a customer's CRM.
func TestModuleContainersStayWhenTheRowCannotBeRead(t *testing.T) {
	row := withModulesOff(t)
	row.err = errors.New("connection refused")
	none := func(context.Context) map[localsidecars.Backend]bool { return map[localsidecars.Backend]bool{} }
	if !withModulesWanted(none)(t.Context())["crm"] {
		t.Fatal("an unreadable row stopped the module's containers")
	}
}

func TestModuleSkillIsHiddenWhileOff(t *testing.T) {
	withModulesOff(t, modules.CRM)
	if !skillHidden("crm-aura") || skillHidden("memory-aura") {
		t.Fatal("only the skill of the module that is off should be hidden")
	}
}

// Off then on: the tools go at once, and what is applied at the end is what the row says.
func TestModuleSwitchFollowsTheRow(t *testing.T) {
	withMemoryMCPRegistry(t)
	t.Setenv("AURA_IN_CONTAINER", "1")
	row := withModulesOff(t)
	live := newTestLiveMount()
	t.Cleanup(func() { _ = live.Close() })
	closed := 0
	live.closers["crm"] = func() error { closed++; return nil }
	sw := newModuleSwitch(t.Context(), row, live, nil)

	if err := sw.Switch(t.Context(), modules.CRM, false, "admin"); err != nil {
		t.Fatal(err)
	}
	if closed != 1 || sw.On(t.Context(), modules.CRM) || len(sw.Names(t.Context())) != 0 {
		t.Fatalf("after turning off: closed=%d, names=%v", closed, sw.Names(t.Context()))
	}
	scheduled := make(chan struct{})
	live.sleep = func(ctx context.Context, _ time.Duration) error {
		close(scheduled)
		<-ctx.Done()
		return ctx.Err()
	}
	if err := sw.Switch(t.Context(), modules.CRM, true, "admin"); err != nil {
		t.Fatal(err)
	}
	waitDone(t, scheduled, "turning on scheduled no mount")
	page, err := sw.Installation(t.Context())
	if err != nil || page.Installation != testInstallation || len(page.Modules) != 1 {
		t.Fatalf("Installation = %+v, %v", page, err)
	}
	if got := page.Modules[0]; !got.On || got.Reason != string(modules.ReasonTrial) || got.Until == nil || got.State != localsidecars.StateUnknown {
		t.Fatalf("the module = %+v", got)
	}
	if err := sw.Switch(t.Context(), "cmms", true, "admin"); !errors.Is(err, modules.ErrUnknown) {
		t.Fatalf("switching no module = %v, want ErrUnknown", err)
	}
}

// stoppedByHand is a Docker daemon in which a container runs once it is started, until somebody
// stops it before the loop's second look.
type stoppedByHand struct{ running map[string]bool }

func (e stoppedByHand) Observe(_ context.Context, name string) (localsidecars.Observed, error) {
	obs := localsidecars.Observed{Exists: true, Running: e.running[name]}
	e.running[name] = false
	return obs, nil
}
func (e stoppedByHand) Start(_ context.Context, name string) error {
	e.running[name] = true
	return nil
}
func (stoppedByHand) Stop(context.Context, string) error { return nil }

// A container the loop started once and that stopped again is not "starting" for ever.
func TestModuleWhoseContainerStoppedAgainDidNotStart(t *testing.T) {
	row := withModulesOff(t)
	engine := stoppedByHand{running: map[string]bool{}}
	loop := localsidecars.NewLoop(engine, withModulesWanted(func(context.Context) map[localsidecars.Backend]bool {
		return map[localsidecars.Backend]bool{}
	}), managedSidecars())
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { loop.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	sw := newModuleSwitch(t.Context(), row, newTestLiveMount(), loop)
	states := []string{}
	eventually(t, func() bool {
		loop.Nudge()
		page, err := sw.Installation(t.Context())
		if err != nil {
			return false
		}
		states = append(states, page.Modules[0].State)
		return page.Modules[0].State == localsidecars.StateStartFailed
	}, "a container stopped again never read as not started")
	if slices.Contains(states, localsidecars.StateStopped) {
		t.Fatalf("the page said the module was stopped, which it reads as starting: %v", states)
	}
}

func TestModuleServersNamesEveryRowOfTheRecipe(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{Version: mcp.ManagedConfigVersion, MCPServers: map[string]mcp.ManagedServer{
		"clienti": crmServer(t), "crm": crmServer(t),
	}})
	got := moduleServers(t.Context(), modules.CRM)
	slices.Sort(got)
	if !slices.Equal(got, []string{"clienti", "crm"}) {
		t.Fatalf("moduleServers = %v", got)
	}
}

// Nobody touches anything: the trial ends, and the tools go by themselves.
func TestModuleGoesWhenTheTrialEnds(t *testing.T) {
	withMemoryMCPRegistry(t)
	row := withModulesOff(t)
	live := newTestLiveMount()
	t.Cleanup(func() { _ = live.Close() })
	closed := make(chan struct{})
	live.closers["crm"] = func() error { close(closed); return nil }
	sw := newModuleSwitch(t.Context(), row, live, nil)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { sw.follow(ctx, time.Millisecond); close(done) }()

	row.set(func(r *moduleRow) { r.created = time.Now().Add(-31 * 24 * time.Hour) })
	waitDone(t, closed, "the tools outlived the trial")
	cancel()
	waitDone(t, done, "follow outlived its context")

	if err := sw.Switch(t.Context(), modules.CRM, true, "admin"); !errors.Is(err, modules.ErrNotAllowed) {
		t.Fatalf("turning on what is not allowed = %v", err)
	}
	if err := sw.Switch(t.Context(), modules.CRM, false, "admin"); err != nil {
		t.Fatalf("turning off what is not allowed = %v", err)
	}
	if err := sw.SetLicence(t.Context(), "ciao", "admin"); !errors.Is(err, modules.ErrMalformed) || row.licence != "" {
		t.Fatalf("SetLicence of no licence = %v, stored %q", err, row.licence)
	}
}

// overtaken is a store in which another administrator's switch lands right after each one.
type overtaken struct{ *moduleRow }

func (o overtaken) SetOff(ctx context.Context, name string, off bool, by string) error {
	if err := o.moduleRow.SetOff(ctx, name, off, by); err != nil {
		return err
	}
	return o.moduleRow.SetOff(ctx, name, !off, "someone else")
}

func TestModuleSwitchAppliesTheRowAndNotTheRequest(t *testing.T) {
	withMemoryMCPRegistry(t)
	row := withModulesOff(t)
	live := newTestLiveMount()
	t.Cleanup(func() { _ = live.Close() })
	live.closers["crm"] = func() error { t.Error("the overtaken switch took the tools away"); return nil }
	sw := newModuleSwitch(t.Context(), overtaken{row}, live, nil)
	if err := sw.Switch(t.Context(), modules.CRM, false, "admin"); err != nil {
		t.Fatal(err)
	}
	live.closers["crm"] = func() error { return nil }
}

// A name that is not Compose's own would leave the module running, or never start it.
func TestManagedSidecarsAreComposeContainers(t *testing.T) {
	compose, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, sc := range managedSidecars() {
		if !strings.Contains(string(compose), "container_name: "+sc.Name+"\n") {
			t.Errorf("compose.yaml has no container %q", sc.Name)
		}
		if sc.After != "" && !seen[sc.After] {
			t.Errorf("%s starts after %q, which is not before it", sc.Name, sc.After)
		}
		seen[sc.Name] = true
	}
	for _, m := range modules.All() {
		for _, name := range m.Containers {
			if !seen[name] {
				t.Errorf("the loop does not know %q", name)
			}
		}
	}
}

// Both libraries, the agent's and the CLI's, follow the switch.
func TestSkillLoadersHideAModuleThatIsOff(t *testing.T) {
	cfg := rootsConfig(t)
	seedSkill(t, cfg.SkillsDir, "crm-aura", "THE CRM", false)
	row := withModulesOff(t)
	for name, loader := range map[string]*skills.Loader{
		"agent": newIdentityLoaders(cfg, nil).forIdentity(t.Context(), ""),
		"cli":   cliSkillLoader(t.Context(), cfg, ""),
	} {
		_ = row.SetOff(t.Context(), modules.CRM, false, "")
		if _, ok := loader.Get("crm-aura"); !ok {
			t.Fatalf("%s: the skill is missing while the module is on", name)
		}
		_ = row.SetOff(t.Context(), modules.CRM, true, "")
		if _, ok := loader.Get("crm-aura"); ok {
			t.Errorf("%s: the skill of a module that is off is offered", name)
		}
	}
}

func TestMCPEnableSaysTheModuleIsOff(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{Version: mcp.ManagedConfigVersion, MCPServers: map[string]mcp.ManagedServer{"crm": crmServer(t)}})
	withModulesOff(t, modules.CRM)
	var out strings.Builder
	if err := mcpSetEnabled(t.Context(), nil, []string{"crm"}, true, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "its module is off") {
		t.Fatalf("aura mcp enable crm said %q", out.String())
	}
}
