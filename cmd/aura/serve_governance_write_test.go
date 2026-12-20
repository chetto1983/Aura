package main

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/mcp"
)

// Enabling from the cockpit waits on the mount, so it must not spend the boot budget.
func TestSetEnabledMountsWithoutTheBootBudget(t *testing.T) {
	withBootMountBudget(t)
	withMemoryMCPRegistry(t)
	server, starts := dyingStdioServer(t)
	off := false
	server.Enabled = &off
	seedMCPRegistry(t, mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"slow": server}})

	if _, err := (mcpWriteAdapter{live: newTestLiveMount()}).SetEnabled(context.Background(), "admin", "slow", true); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if got := starts(); got != 1 {
		t.Fatalf("server starts = %d, want exactly 1 while the enable request waits", got)
	}
}

// The Maps MCP on the lab VM, 2026-12-13: an env edit was saved, but the mounted server kept
// dialling with the Env it was mounted with, so the new key took effect only after a manual
// disable/enable.
func TestSetServerEnvRemountsARunnableServer(t *testing.T) {
	withBootMountBudget(t)
	withMemoryMCPRegistry(t)
	server, starts := dyingStdioServer(t)
	seedMCPRegistry(t, mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"slow": server}})

	if _, err := (mcpWriteAdapter{live: newTestLiveMount()}).SetServerEnv(context.Background(), "admin", "slow", []string{"FLAG=1"}); err != nil {
		t.Fatalf("SetServerEnv: %v", err)
	}
	if got := starts(); got != 1 {
		t.Fatalf("server starts = %d, want 1: the edit must remount the server", got)
	}
}

func TestSetServerEnvLeavesADisabledServerUnmounted(t *testing.T) {
	withBootMountBudget(t)
	withMemoryMCPRegistry(t)
	server, starts := dyingStdioServer(t)
	off := false
	server.Enabled = &off
	seedMCPRegistry(t, mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"slow": server}})

	if _, err := (mcpWriteAdapter{live: newTestLiveMount()}).SetServerEnv(context.Background(), "admin", "slow", []string{"FLAG=1"}); err != nil {
		t.Fatalf("SetServerEnv: %v", err)
	}
	if got := starts(); got != 0 {
		t.Fatalf("server starts = %d, want 0: an edit must not bring back a disabled server", got)
	}
}

// TrustApprove still probes for the live tool count, so a runnable server starts twice: the
// remount and the probe.
func TestTrustApproveRemountsARunnableServer(t *testing.T) {
	withBootMountBudget(t)
	withMemoryMCPRegistry(t)
	server, starts := dyingStdioServer(t)
	seedMCPRegistry(t, mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"slow": server}})

	if _, err := (mcpWriteAdapter{live: newTestLiveMount()}).TrustApprove(context.Background(), "admin", "slow", mcp.TrustTrustedLocal, "e2e"); err != nil {
		t.Fatalf("TrustApprove: %v", err)
	}
	if got := starts(); got != 2 {
		t.Fatalf("server starts = %d, want 2: the remount and the probe", got)
	}
}

func TestTrustApproveLeavesADisabledServerUnmounted(t *testing.T) {
	withBootMountBudget(t)
	withMemoryMCPRegistry(t)
	server, starts := dyingStdioServer(t)
	off := false
	server.Enabled = &off
	seedMCPRegistry(t, mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"slow": server}})

	if _, err := (mcpWriteAdapter{live: newTestLiveMount()}).TrustApprove(context.Background(), "admin", "slow", mcp.TrustTrustedLocal, "e2e"); err != nil {
		t.Fatalf("TrustApprove: %v", err)
	}
	if got := starts(); got != 1 {
		t.Fatalf("server starts = %d, want 1: the probe only, no mount of a disabled server", got)
	}
}

// Blocking a server's trust takes it out of the runnable set, and out of the live mount with it.
func TestTrustApproveBlockedUnmountsTheServer(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"srv": {Command: "srv-bin"}}})
	live := newTestLiveMount()
	t.Cleanup(func() { _ = live.Close() })
	closed := false
	live.open = func(_, _ context.Context, _ *tools.Registry, _ string, _ mcp.ManagedServer, _ mcptools.MountOptions) (func() error, []string, *mcptools.MountedServer, error) {
		return func() error { closed = true; return nil }, nil, nil, nil
	}
	live.MountNow(context.Background(), "srv", mcp.ManagedServer{Command: "srv-bin"})

	if _, err := (mcpWriteAdapter{live: live}).TrustApprove(context.Background(), "admin", "srv", mcp.TrustBlocked, "e2e"); err != nil {
		t.Fatalf("TrustApprove: %v", err)
	}
	if !closed {
		t.Fatal("a blocked server's session is still open")
	}
}

// A refused edit saves nothing: the check runs inside the registry transaction, before it commits.
func TestSetServerEnvRefusesAKeyARemoteServerIgnores(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"maps": {Type: mcp.ServerTypeStreamableHTTP, URL: "https://mapstools.googleapis.com/mcp"},
	}})

	_, err := (mcpWriteAdapter{live: newTestLiveMount()}).SetServerEnv(context.Background(), "admin", "maps", []string{"GOOGLE_MAPS_API_KEY=x"})
	if ignored, ok := errors.AsType[*mcp.RemoteEnvIgnoredError](err); !ok || ignored.Key != "GOOGLE_MAPS_API_KEY" {
		t.Fatalf("SetServerEnv = %v, want *mcp.RemoteEnvIgnoredError for GOOGLE_MAPS_API_KEY", err)
	}
	if env := readMCPRegistry(t).MCPServers["maps"].Env; len(env) != 0 {
		t.Fatalf("maps Env = %v after a refused edit, want it unchanged (empty)", env)
	}
}

func TestInstallServerRefusesAKeyARemoteServerIgnores(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{})

	_, err := (mcpWriteAdapter{live: newTestLiveMount()}).InstallServer(context.Background(), "admin", agui.MCPInstallRequest{
		Name: "maps", URL: "https://mapstools.googleapis.com/mcp", Env: []string{"GOOGLE_MAPS_API_KEY=x"},
	})
	if _, ok := errors.AsType[*mcp.RemoteEnvIgnoredError](err); !ok {
		t.Fatalf("InstallServer = %v, want *mcp.RemoteEnvIgnoredError", err)
	}
	if _, ok := readMCPRegistry(t).MCPServers["maps"]; ok {
		t.Fatal("a refused install left a registry row")
	}
}

func TestSetEnabledCanDisableAnImplicitDefaultOnRecipe(t *testing.T) {
	t.Setenv("AURA_IN_CONTAINER", "1")
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{})

	if _, err := (mcpWriteAdapter{live: newTestLiveMount()}).SetEnabled(context.Background(), "admin", "whatsapp", false); err != nil {
		t.Fatalf("SetEnabled(default-on whatsapp): %v", err)
	}

	server, ok := readMCPRegistry(t).MCPServers["whatsapp"]
	if !ok {
		t.Fatal("disabling default-on whatsapp did not persist an explicit override")
	}
	if server.Enabled == nil || *server.Enabled {
		t.Fatalf("whatsapp Enabled = %v, want explicit false", server.Enabled)
	}
}

// The lab VM's calendar recipe, 2026-10-10 (whatsapp stands in since the PIM retired): disabling
// then enabling the default-on recipe left an explicit enabled row outside the defined "default"
// profile. The runnable set dropped it and default-on injection deferred to the row, so the
// first-party keeper stopped renewing its token and the board read "dial failed" once the last one
// expired.
func TestSetEnabledPutsARecipeBackInTheRunnableSet(t *testing.T) {
	t.Setenv("AURA_IN_CONTAINER", "1")
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{
		Profiles: map[string]mcp.ManagedProfile{mcp.DefaultMCPProfile: {Servers: []string{"linear"}}},
		MCPServers: map[string]mcp.ManagedServer{
			"linear": {Type: mcp.ServerTypeStreamableHTTP, URL: "https://mcp.linear.app/mcp"},
		},
	})

	for _, enabled := range []bool{false, true} {
		if _, err := (mcpWriteAdapter{}).SetEnabled(context.Background(), "admin", "whatsapp", enabled); err != nil {
			t.Fatalf("SetEnabled(whatsapp, %v): %v", enabled, err)
		}
	}

	servers, err := firstPartyMCPServers()
	if err != nil {
		t.Fatalf("firstPartyMCPServers: %v", err)
	}
	if _, ok := servers["whatsapp"]; !ok {
		t.Fatalf("re-enabled whatsapp is not kept by the first-party keeper: %v", slices.Sorted(maps.Keys(servers)))
	}
	if _, policies, _ := mcpRuntimeSet(); policies["linear"].URL == "" {
		t.Fatal("re-enabling whatsapp dropped linear from the runnable set")
	}
}

// With no profile defined every server runs, so an enable must not define one that holds
// only the server it enabled.
func TestSetEnabledLeavesAnUndefinedProfileUndefined(t *testing.T) {
	t.Setenv("AURA_IN_CONTAINER", "1")
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"linear": {Type: mcp.ServerTypeStreamableHTTP, URL: "https://mcp.linear.app/mcp"},
	}})

	for _, enabled := range []bool{false, true} {
		if _, err := (mcpWriteAdapter{}).SetEnabled(context.Background(), "admin", "whatsapp", enabled); err != nil {
			t.Fatalf("SetEnabled(whatsapp, %v): %v", enabled, err)
		}
	}

	if profiles := readMCPRegistry(t).Profiles; len(profiles) != 0 {
		t.Fatalf("enable defined profiles %v, want none", profiles)
	}
	_, policies, err := mcpRuntimeSet()
	if err != nil {
		t.Fatalf("mcpRuntimeSet: %v", err)
	}
	for _, name := range []string{"whatsapp", "linear"} {
		if _, ok := policies[name]; !ok {
			t.Fatalf("%s is not runnable after the enable: %v", name, slices.Sorted(maps.Keys(policies)))
		}
	}
}

// TestValidateTrustClassReason proves the hoisted single-source-of-truth validator
// (D-13/Pitfall #5): a known trust class AND a non-empty reason are both required, with
// surrounding whitespace trimmed on success.
func TestValidateTrustClassReason(t *testing.T) {
	cases := []struct {
		name       string
		class      string
		reason     string
		wantErr    bool
		wantClass  string
		wantReason string
	}{
		{"valid trusted_local", mcp.TrustTrustedLocal, "operator vetted", false, mcp.TrustTrustedLocal, "operator vetted"},
		{"valid trims surrounding whitespace", "  " + mcp.TrustTrustedLocal + "  ", "  operator vetted  ", false, mcp.TrustTrustedLocal, "operator vetted"},
		{"empty class", "", "operator vetted", true, "", ""},
		{"blank class", "   ", "operator vetted", true, "", ""},
		{"empty reason", mcp.TrustTrustedLocal, "", true, "", ""},
		{"blank reason", mcp.TrustTrustedLocal, "   ", true, "", ""},
		{"unknown class", "super_trusted", "operator vetted", true, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			gotClass, gotReason, err := validateTrustClassReason(c.class, c.reason)
			if c.wantErr {
				if err == nil {
					t.Fatalf("validateTrustClassReason(%q, %q) succeeded, want error", c.class, c.reason)
				}
				return
			}
			if err != nil {
				t.Fatalf("validateTrustClassReason(%q, %q) = %v, want success", c.class, c.reason, err)
			}
			if gotClass != c.wantClass || gotReason != c.wantReason {
				t.Fatalf("validateTrustClassReason(%q, %q) = (%q, %q), want (%q, %q)", c.class, c.reason, gotClass, gotReason, c.wantClass, c.wantReason)
			}
		})
	}
}

// TestTrustApproveRejectsInvalidClassOrReason proves the F-038/Pitfall#5 dead-fallback
// removal: TrustApprove itself now enforces validateTrustClassReason (class known +
// reason non-blank), so neither the web caller nor any future CLI caller can reach the old
// `class == "" -> trusted_local` default. Every case supplies a nil *pgxpool.Pool: if
// TrustApprove ever again reached WriteConfigWithAudit for one of these invalid inputs, the
// nil-pool tx.Begin would panic — so a passing (non-panicking) test proves no config/audit
// write was attempted, matching the plan's "no config write, no audit row" requirement.
func TestTrustApproveRejectsInvalidClassOrReason(t *testing.T) {
	withMemoryMCPRegistry(t)
	seed := mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"srv": {Command: "srv-bin"},
	}}
	seedMCPRegistry(t, seed)
	before := readMCPRegistry(t)

	cases := []struct {
		name   string
		class  string
		reason string
	}{
		{"empty class", "", "operator vetted"},
		{"blank class", "   ", "operator vetted"},
		{"empty reason", mcp.TrustTrustedLocal, ""},
		{"blank reason", mcp.TrustTrustedLocal, "   "},
		{"unknown class", "super_trusted", "operator vetted"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := mcpWriteAdapter{pool: nil}
			if _, err := a.TrustApprove(context.Background(), "cli:tester", "srv", c.class, c.reason); err == nil {
				t.Fatal("TrustApprove succeeded, want a validation error")
			}
			if after := readMCPRegistry(t); !reflect.DeepEqual(after.MCPServers, before.MCPServers) {
				t.Fatal("TrustApprove wrote the registry despite a validation failure")
			}
		})
	}
}

// TestAddToProfileJoinsTheActiveProfile pins the asymmetry that made a cockpit install look like it worked
// and then do nothing: the server was written to the registry but never joined the profile,
// and ProfileServerNames — not MCPServers — is what decides the runnable set.
func TestAddToProfileJoinsTheActiveProfile(t *testing.T) {
	t.Run("adds the server to the active profile", func(t *testing.T) {
		doc := mcp.ManagedConfig{
			ActiveProfile: "work",
			Profiles:      map[string]mcp.ManagedProfile{"work": {Servers: []string{"memory"}}},
			MCPServers:    map[string]mcp.ManagedServer{"memory": {Command: "node"}, "slack": {URL: "https://mcp.slack.com/mcp"}},
		}
		doc.AddToProfile(doc.ActiveProfileName(), "slack")
		if got := doc.ProfileServerNames(""); !slices.Contains(got, "slack") {
			t.Fatalf("installed server missing from the runnable set: %v", got)
		}
	})

	t.Run("is idempotent", func(t *testing.T) {
		doc := mcp.ManagedConfig{
			Profiles:   map[string]mcp.ManagedProfile{mcp.DefaultMCPProfile: {Servers: []string{"slack"}}},
			MCPServers: map[string]mcp.ManagedServer{"slack": {URL: "https://mcp.slack.com/mcp"}},
		}
		doc.AddToProfile(doc.ActiveProfileName(), "slack")
		if got := doc.Profiles[mcp.DefaultMCPProfile].Servers; len(got) != 1 {
			t.Fatalf("re-installing duplicated the profile entry: %v", got)
		}
	})

	t.Run("creates the profile map when the config has none", func(t *testing.T) {
		doc := mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"slack": {URL: "https://mcp.slack.com/mcp"}}}
		doc.AddToProfile(doc.ActiveProfileName(), "slack")
		if got := doc.ProfileServerNames(""); !slices.Contains(got, "slack") {
			t.Fatalf("server missing after profile map was created: %v", got)
		}
	})
}
