package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/mcp/mcpenv"
	"github.com/jackc/pgx/v5/pgxpool"
)

// serve_governance_write.go wires the composition-root concrete adapter for the Phase-29
// MCP WRITE surface (MCPW-01/02/03). The agui consumer declares the narrow MCPWriteProvider
// seam (governance_write_seam.go); mcpWriteAdapter satisfies it over the existing daemon
// primitives — LoadManagedConfig + the catalog + manager.SetServerEnv + the plan-01/task-1
// atomic WriteConfigWithAudit (temp→tx→rename + one mcp_audit row) + mcp.ProbeServer.
//
// Each method applies its change through updateManagedMCPConfig: inside the daemon's registry
// lock, on the registry as it is at that moment, saved with its audit row in one transaction.
// A nil pool (no DB) leaves the provider unset → the routes answer 503. Boot is best-effort
// (the SetGovernanceProviders precedent): a wiring failure never aborts daemon boot.

// mcpWriteAdapter satisfies agui.MCPWriteProvider over the Postgres registry + the shared
// pool. It holds no path and caches no document: every method reloads the registry, so a
// mutation is always applied over the freshest servers.
type mcpWriteAdapter struct {
	pool *pgxpool.Pool
	// live mounts and unmounts against the running registry, so an install is usable, an
	// env or trust edit takes effect, and a remove stops being offered without a restart. Nil
	// under `aura chat`, where there is no long-lived registry to keep in step.
	live *liveMCPMount
	// prep materialises a stdio server's environment at install (#211). Nil is a
	// passthrough, which keeps a deployment with no configured root working exactly as
	// before rather than failing every install.
	prep *mcpenv.Preparer
}

// mcpRegistryDestination is what the install preview names as the place the server lands.
// It used to be a filesystem path, which was only ever meaningful to somebody with a shell
// inside the container; the registry is a table, and saying so is both shorter and true.
const mcpRegistryDestination = "postgres: aura.mcp_server"

func (a mcpWriteAdapter) InstallServer(ctx context.Context, actor string, req agui.MCPInstallRequest) (agui.MCPWriteResult, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return agui.MCPWriteResult{}, fmt.Errorf("mcp install: server name is required")
	}
	// Checked here so a duplicate costs no verification, and again inside the registry lock,
	// since another writer may take the name while this install verifies.
	doc, err := a.load()
	if err != nil {
		return agui.MCPWriteResult{}, err
	}
	if _, exists := doc.MCPServers[name]; exists {
		return agui.MCPWriteResult{}, agui.ErrMCPServerExists
	}

	server, cliEquiv, err := buildInstallServer(req)
	if err != nil {
		return agui.MCPWriteResult{}, err
	}
	if err := mcp.RefuseIgnoredRemoteEnv(name, server); err != nil {
		return agui.MCPWriteResult{}, err
	}
	// Amendment #211: prepare and verify BEFORE the save. This handler used to save first and
	// probe after, fail-soft, so a stdio server that could not start was stored and merely
	// annotated — the operator read "installed" and got a row that would never mount.
	// The preparation report is not projected: the panel closes on success, so the only thing
	// an operator needs from here is the REFUSAL, which travels as the 502's reason. The CLI,
	// which stays open, prints it.
	server, _, verified, err := mcpInstallGuard(ctx, a.prep, name, server, a.live.box())
	if err != nil {
		return agui.MCPWriteResult{}, err
	}
	if err := a.update(ctx, mcpmanager.MCPAuditInsert{
		ActorIdentityID: actor, Action: "install", ServerName: name,
	}, func(doc *mcp.ManagedConfig) error {
		if _, exists := doc.MCPServers[name]; exists {
			return agui.ErrMCPServerExists
		}
		doc.MCPServers[name] = server
		doc.AddToProfile(doc.ActiveProfileName(), name)
		return nil
	}); err != nil {
		return agui.MCPWriteResult{}, err
	}

	a.live.MountNow(ctx, name, server)
	// Verification already dialled this server and counted its tools. Probing again would
	// spawn it a second time to recompute a number we hold (audit A5); only a transport
	// prepareAndVerify does not verify still needs its own probe.
	probe := verified
	if probe == nil {
		probe = a.probe(ctx, name, server)
	}
	return agui.MCPWriteResult{
		Name:          name,
		Server:        server,
		CLIEquivalent: cliEquiv,
		Destination:   mcpRegistryDestination,
		Warnings:      placeholderWarnings(req.Recipe, server.Env),
		Probe:         probe,
	}, nil
}

func (a mcpWriteAdapter) SetServerEnv(ctx context.Context, actor, name string, submitted []string) (agui.MCPWriteResult, error) {
	var server mcp.ManagedServer
	var runnable bool
	if err := a.update(ctx, mcpmanager.MCPAuditInsert{
		ActorIdentityID: actor, Action: "edit", ServerName: name,
	}, func(doc *mcp.ManagedConfig) error {
		if err := mcpmanager.SetServerEnv(doc, name, submitted); err != nil {
			return mapManagerErr(err)
		}
		if err := mcp.RefuseIgnoredRemoteEnv(name, doc.MCPServers[name]); err != nil {
			return err
		}
		var err error
		server, runnable, err = runnableAfter(doc, name)
		return err
	}); err != nil {
		return agui.MCPWriteResult{}, err
	}
	a.remountIf(ctx, runnable, name, server)
	return agui.MCPWriteResult{
		Name:     name,
		Server:   server,
		Warnings: placeholderWarnings(recipeOf(server), server.Env),
	}, nil
}

func (a mcpWriteAdapter) TrustApprove(ctx context.Context, actor, name, class, reason string) (agui.MCPWriteResult, error) {
	class, reason, err := validateTrustClassReason(class, reason)
	if err != nil {
		return agui.MCPWriteResult{}, err
	}
	var server mcp.ManagedServer
	var runnable bool
	if err := a.update(ctx, mcpmanager.MCPAuditInsert{
		ActorIdentityID: actor, Action: "trust", ServerName: name, Reason: reason,
	}, func(doc *mcp.ManagedConfig) error {
		var ok bool
		if server, ok = doc.MCPServers[name]; !ok {
			return agui.ErrMCPServerNotFound
		}
		// Operator-direct trust-approve (D-12): populate the today-empty ApprovedBy/At/Reason.
		server.Trust = mcp.ManagedTrust{
			Class:      class,
			ApprovedBy: actor,
			ApprovedAt: time.Now().UTC().Format(time.RFC3339),
			Reason:     reason,
		}
		doc.MCPServers[name] = server
		var err error
		server, runnable, err = runnableAfter(doc, name)
		return err
	}); err != nil {
		return agui.MCPWriteResult{}, err
	}
	a.remountIf(ctx, runnable, name, server)
	return agui.MCPWriteResult{Name: name, Server: server, Probe: a.probe(ctx, name, server)}, nil
}

// runnableAfter reads name back from a document just changed, and whether the runtime set
// would run it: a disabled server, or one outside the active profile, is not mounted at boot,
// and an edit must not mount it either.
func runnableAfter(doc *mcp.ManagedConfig, name string) (mcp.ManagedServer, bool, error) {
	runnable, err := mcpmanager.RunnableManagedServers(*doc)
	if err != nil {
		return mcp.ManagedServer{}, false, err
	}
	_, ok := runnable[name]
	return doc.MCPServers[name], ok, nil
}

// remountIf replaces a runnable server's live mount after an edit, and drops one the edit made
// unrunnable (trust set to blocked). A mounted server keeps the declaration it was opened with
// and every reconnect reuses it, so without this an env or trust change waited for the next
// disable/enable or restart (the lab VM's Maps key, 2026-12-13).
func (a mcpWriteAdapter) remountIf(ctx context.Context, runnable bool, name string, server mcp.ManagedServer) {
	if runnable {
		a.live.MountNow(ctx, name, server)
	} else {
		a.live.Unmount(name)
	}
}

// validateTrustClassReason is the single source of truth for MCPH-03/D-13's trust-approve
// validation: a known trust class AND a non-empty reason are both required. Both TrustApprove
// (the web + operator-direct path) and the CLI `aura mcp trust` (mcp_profile.go) call this SAME
// helper, so the CLI can never reintroduce F-038 by reaching a silent empty-class default
// (Pitfall #5) — there is no other route to mutate Trust. It returns the trimmed class/reason.
func validateTrustClassReason(class, reason string) (string, string, error) {
	class = strings.TrimSpace(class)
	reason = strings.TrimSpace(reason)
	if class == "" || reason == "" || !mcp.IsKnownTrust(class) {
		return "", "", fmt.Errorf("mcp trust: a known trust class and a non-empty reason are required")
	}
	return class, reason, nil
}

func (a mcpWriteAdapter) SetEnabled(ctx context.Context, actor, name string, enabled bool) (agui.MCPWriteResult, error) {
	action := "disable"
	if enabled {
		action = "enable"
	}
	var server mcp.ManagedServer
	if err := a.update(ctx, mcpmanager.MCPAuditInsert{
		ActorIdentityID: actor, Action: action, ServerName: name,
	}, func(doc *mcp.ManagedConfig) error {
		var ok bool
		if server, ok = doc.MCPServers[name]; !ok {
			// Default-on recipes have no registry row until the operator changes them. Resolve
			// the active policy and persist that recipe with the requested flag; this is the
			// explicit override RuntimeSet already treats as authoritative.
			_, policies, err := mcpmanager.RuntimeSet(*doc)
			if err != nil {
				return err
			}
			if server, ok = policies[name]; !ok {
				return agui.ErrMCPServerNotFound
			}
		}
		server.Enabled = &enabled
		doc.MCPServers[name] = server
		// The flag alone does not make a server runnable once a profile is defined: a row
		// outside it is dropped from the runnable set, and default-on injection defers to the
		// row. That is how disable-then-enable lost the lab VM's calendar (2026-10-10). With no
		// profile defined every server runs, and defining one here would narrow that set to
		// this server.
		if _, defined := doc.Profiles[doc.ActiveProfileName()]; enabled && defined {
			doc.AddToProfile(doc.ActiveProfileName(), name)
		}
		return nil
	}); err != nil {
		return agui.MCPWriteResult{}, err
	}
	if enabled {
		a.live.MountNow(ctx, name, server)
	} else {
		a.live.Unmount(name)
	}
	return agui.MCPWriteResult{Name: name, Server: server}, nil
}

func (a mcpWriteAdapter) RemoveServer(ctx context.Context, actor, name string) error {
	if err := a.update(ctx, mcpmanager.MCPAuditInsert{
		ActorIdentityID: actor, Action: "remove", ServerName: name,
	}, func(doc *mcp.ManagedConfig) error {
		if !doc.RemoveServer(name) {
			return agui.ErrMCPServerNotFound
		}
		return nil
	}); err != nil {
		return err
	}
	// A removed server must stop being offered to the model now, not at the next restart.
	// The operator reported the mirror of this bug on 2026-08-24: Remove reported success
	// and the row stayed on screen.
	a.live.Unmount(name)
	// And its prepared environment goes with it, for the same reason (audit A6).
	if err := a.prep.Remove(name); err != nil {
		return err
	}
	return nil
}

// update applies one change to the registry with its audit row in one transaction, so a
// governance mutation is never applied without its ledger entry (MCPH-07), and inside the
// daemon's registry lock, so it is never lost to another writer.
func (a mcpWriteAdapter) update(ctx context.Context, in mcpmanager.MCPAuditInsert, fn func(*mcp.ManagedConfig) error) error {
	return updateManagedMCPConfig(ctx, a.pool, in, fn)
}

// load reads the registry for a check that writes nothing: InstallServer's duplicate check
// before its verification. Writes go through update, which loads inside the registry lock.
func (a mcpWriteAdapter) load() (mcp.ManagedConfig, error) {
	doc, err := loadManagedMCPConfig()
	if err != nil {
		return mcp.ManagedConfig{}, fmt.Errorf("load managed MCP config: %w", err)
	}
	mcp.Normalize(&doc)
	return doc, nil
}

// probe runs the bounded post-write live tool-count probe (fail-soft, per-row, 15 s). A
// hung/dead server yields OK=false for its own result only, never blocking the response.
func (a mcpWriteAdapter) probe(ctx context.Context, name string, server mcp.ManagedServer) *mcp.ProbeResult {
	pctx, cancel := context.WithTimeout(ctx, mcpProbeTimeout)
	defer cancel()
	res := probeManagedMCPServer(pctx, name, server, a.live.box())
	return &res
}

// buildInstallServer resolves the install request into a ManagedServer + its CLI-equivalent
// preview. A recipe name resolves against the built-in catalog (its launch spec + trust);
// otherwise a custom stdio (command) or HTTP (url) server is built. Operator-supplied env is
// merged onto the recipe/custom base.
func buildInstallServer(req agui.MCPInstallRequest) (mcp.ManagedServer, string, error) {
	recipe := strings.TrimSpace(req.Recipe)
	url := strings.TrimSpace(req.URL)
	command := strings.TrimSpace(req.Command)
	runtime := mcp.ManagedRuntime{Kind: strings.TrimSpace(req.Runtime), InitTimeoutSec: req.InitTimeoutSec}
	if (recipe != "" || command == "") && (runtime.Kind != "" || runtime.InitTimeoutSec != 0) {
		return mcp.ManagedServer{}, "", fmt.Errorf("mcp install: a runtime is declared only for a custom stdio server")
	}
	if recipe != "" {
		entry, ok := mcpmanager.LookupCatalog(recipe)
		if !ok {
			return mcp.ManagedServer{}, "", fmt.Errorf("mcp install: unknown recipe %q", recipe)
		}
		server := entry.Server
		if len(req.Env) > 0 {
			server.Env = append(append([]string{}, server.Env...), req.Env...)
		}
		return server, "aura mcp install " + recipe, nil
	}

	if url == "" && command == "" {
		return mcp.ManagedServer{}, "", fmt.Errorf("mcp install: a custom server needs a command (stdio) or url (http)")
	}
	server := mcp.ManagedServer{
		Command: command,
		Args:    req.Args,
		Env:     req.Env,
		URL:     url,
		Type:    strings.TrimSpace(req.Type),
		Source:  "custom",
		Runtime: runtime,
		// No trust class: Classify resolves one from the transport. Installing IS the
		// authorization — this route is admin-gated (identity.create), so the human who
		// reached it already made the decision a trust-approve would have asked for a
		// second time.
	}
	cli := "aura mcp add " + req.Name
	if runtime.Kind == mcp.RuntimeKindBox {
		cli += " --box"
	}
	if runtime.InitTimeoutSec != 0 {
		cli += fmt.Sprintf(" --init-timeout %d", runtime.InitTimeoutSec)
	}
	if url != "" {
		cli += " --url " + url
	}
	if command != "" {
		// The arguments belong in the preview: without them it names a command the CLI would
		// not run, and for a resolver launch they carry the package itself.
		cli += " -- " + strings.Join(append([]string{command}, req.Args...), " ")
	}
	return server, cli, nil
}

// placeholderWarnings returns the soft warning list for a recipe's required env vars still
// holding a placeholder/empty value (MCPW-02 soft warning — informational, the save still
// succeeded). A non-recipe server (no RequiredEnv source) yields no warnings.
func placeholderWarnings(recipe string, env []string) []string {
	recipe = strings.TrimSpace(recipe)
	if recipe == "" {
		return nil
	}
	entry, ok := mcpmanager.LookupCatalog(recipe)
	if !ok || len(entry.RequiredEnv) == 0 {
		return nil
	}
	have := map[string]string{}
	for _, e := range env {
		if k, v, ok := strings.Cut(e, "="); ok {
			have[k] = v
		}
	}
	var warnings []string
	for _, key := range entry.RequiredEnv {
		v, present := have[key]
		if !present || v == "" || v == "${"+key+"}" {
			warnings = append(warnings, fmt.Sprintf("required env %q is still unset — the server stays blocked until it is filled", key))
		}
	}
	return warnings
}

// recipeOf returns the recipe name a server was installed from (its "recipe:<name>" source),
// or "" for a custom server — so an env edit can re-derive the RequiredEnv soft warnings.
func recipeOf(server mcp.ManagedServer) string {
	if rest, ok := strings.CutPrefix(strings.TrimSpace(server.Source), "recipe:"); ok {
		return rest
	}
	return ""
}

// mapManagerErr maps the manager-package sentinels onto the agui write sentinels so the
// handler classifies a missing server as 404 without importing the manager package.
func mapManagerErr(err error) error {
	if errors.Is(err, mcpmanager.ErrServerNotFound) {
		return agui.ErrMCPServerNotFound
	}
	return err
}

// buildMCPWriteProvider constructs the concrete MCP write provider best-effort: a nil pool
// (no DB) leaves it nil → the routes answer 503. Never aborts boot (the
// SetGovernanceProviders precedent).
func buildMCPWriteProvider(pool *pgxpool.Pool, live *liveMCPMount, prep *mcpenv.Preparer) agui.MCPWriteProvider {
	if pool == nil {
		return nil
	}
	return mcpWriteAdapter{pool: pool, live: live, prep: prep}
}
