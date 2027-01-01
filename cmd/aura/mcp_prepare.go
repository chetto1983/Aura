package main

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/mcp/mcpenv"
)

// mcp_prepare.go is the install-time half of amendment #211, shared by `aura mcp add` and the
// cockpit's install handler so a server cannot be installed one way and left unprepared the
// other.
//
// Installing a stdio server used to mean storing a launch declaration. This turns it into
// three steps — prepare the environment, rewrite the launch to absolute paths inside it,
// verify it actually handshakes — and only a server that passes all three is written to the
// registry. Verification is mcp.ProbeServer, which already dials, completes initialize and
// counts tools/list; there is no second verifier here.

// installVerifyTimeout bounds the handshake an install waits for. A stdio server that needs
// longer than this to answer initialize on a PREPARED environment is not slow, it is broken:
// preparation already did the fetching, so the process is starting a local binary.
const installVerifyTimeout = 30 * time.Second

// installPrepareTimeout bounds the environment build. It is generous because this step does
// the fetching the mount no longer will — a git-hosted server is cloned and built here
// (measured 2026-09-05: 16s for calculator-mcp-server on a cold environment) — but it is
// bounded because the cockpit runs it on a request goroutine, and the daemon's HTTP server
// sets no write timeout: a resolver waiting forever on a dead index would otherwise hold that
// request open for as long as the browser stayed on the page.
const installPrepareTimeout = 5 * time.Minute

// execPreparer builds the live preparer. A nil-safe zero value (no root configured) makes
// Prepare a passthrough, which is what `aura chat` and the tests without a filesystem want.
func execPreparer(cfg *config.Config) *mcpenv.Preparer {
	if cfg == nil || strings.TrimSpace(cfg.MCPEnvDir) == "" {
		return nil
	}
	return &mcpenv.Preparer{Root: cfg.MCPEnvDir, Run: runPrepareCommand}
}

// runPrepareCommand runs one preparation step. The argv is built by mcpenv from a fixed verb
// set (uv/npm) plus the package the operator named, never from a shell string, so there is no
// interpretation step for an argument to escape through.
//
// The environment is mcp.InstallerEnv, not this process's: an installer runs the package's own
// setup code, so inheriting Aura's environment would hand it every secret Aura holds. Audit
// A1, 2026-09-05 — this used to set no Env at all, while the MOUNT of the same server was
// already narrowed to fourteen keys.
func runPrepareCommand(ctx context.Context, dir, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- fixed verbs (uv/npm), operator-supplied package as a separate argv entry
	cmd.Dir = dir
	cmd.Env = mcp.InstallerEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// mcpInstallGuard is the install-time prepare+verify step, as a seam. Production always uses
// prepareAndVerify; the registry-plumbing tests swap it out because what they exercise is the
// add/list/disable/trust bookkeeping, not whether a fixture command can start a real MCP
// server — the guard itself is covered by its own tests. It is a var rather than a parameter
// so the CLI dispatcher's signature stays the one every verb shares.
var mcpInstallGuard = prepareAndVerify

// prepareAndVerify resolves server into the one that should be stored. For a stdio server it
// prepares the environment, rewrites the launch, and refuses to return unless the result
// completes an MCP handshake; box runs a box-runtime server's handshake in the caller's box. An HTTP
// server has nothing to prepare and is only verified (verifyRemote).
//
// The verification's own ProbeResult is returned, not discarded: it already dialled, completed
// initialize and counted tools/list, and a caller that then probed again spawned the server a
// second time to recompute a number this one had (audit A5). It is nil for a server this does not
// verify, which is the caller's signal to probe for itself.
func prepareAndVerify(ctx context.Context, p *mcpenv.Preparer, name string, server mcp.ManagedServer, box mcp.BoxLauncher) (mcp.ManagedServer, mcpenv.Report, *mcp.ProbeResult, error) {
	// Refused before the handshake, not at the save: a box server's handshake runs in a box
	// the agent's shell can read, so the secret the save refuses would already be in it.
	if err := mcp.ValidateManagedServer(name, server); err != nil {
		return mcp.ManagedServer{}, mcpenv.Report{}, nil, err
	}
	if serverType, _, _ := mcp.Classify(server); serverType != mcp.ServerTypeStdio {
		probe, err := verifyRemote(ctx, name, server)
		if err != nil {
			return mcp.ManagedServer{}, mcpenv.Report{}, nil, err
		}
		return server, mcpenv.Report{}, probe, nil
	}
	// A box server's environment is the box: it fetches itself into the installing identity's
	// caches on its first start there, so nothing is prepared on this host, and the handshake
	// that verifies it gets that first start's budget.
	report := mcpenv.Report{}
	if !mcp.IsBoxRuntime(server) {
		prepareCtx, cancelPrepare := context.WithTimeout(ctx, installPrepareTimeout)
		defer cancelPrepare()
		prepared, rep, err := p.Prepare(prepareCtx, name, mcpenv.Launch{Command: server.Command, Args: server.Args})
		if err != nil {
			return mcp.ManagedServer{}, mcpenv.Report{}, nil, fmt.Errorf("prepare %q: %w", name, err)
		}
		server.Command = prepared.Command
		server.Args = prepared.Args
		report = rep
	}

	verifyCtx, cancel := context.WithTimeout(ctx, max(installVerifyTimeout, mcp.BoxInitTimeout(server)))
	defer cancel()
	probe := mcp.ProbeServerWithOptions(verifyCtx, name, server, mcp.RuntimeEgressPolicy(false, server), mcp.SessionOptions{Box: box})
	if !probe.OK {
		return mcp.ManagedServer{}, mcpenv.Report{}, nil, fmt.Errorf(
			"verify %q: the server did not complete an MCP handshake, so it was not installed: %s", name, probe.Err)
	}
	return server, report, &probe, nil
}

// verifyRemote connects to a remote server before it is stored, and refuses one that cannot work.
// Until 2027-01-01 the save came first: an address Aura blocks, a host that does not exist and a
// refused key all became connectors, tried again in the background for ever.
//
// Two answers that are not a success are stored all the same, because what is missing comes after
// the save: a server that asks for a sign-in, and one whose key is declared but not typed yet, as
// mcp_server adds it. One of Aura's own sidecars is not asked: it may still be starting, and the
// late mount waits for it.
func verifyRemote(ctx context.Context, name string, server mcp.ManagedServer) (*mcp.ProbeResult, error) {
	if mcpmanager.FirstPartyRecipe(server) {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, mcpProbeTimeout)
	defer cancel()
	probe := probeManagedMCPServer(ctx, name, server, nil)
	asksForSignIn := probe.AuthRequired && !hasBearer(server.Env)
	if probe.OK || asksForSignIn || hasUntypedCredential(server.Env) {
		return &probe, nil
	}
	return nil, fmt.Errorf("verify %q: the server did not answer as an MCP server, so it was not installed: %s", name, probe.Err)
}

func hasBearer(env []string) bool {
	return slices.ContainsFunc(env, func(entry string) bool {
		key, value, _ := strings.Cut(entry, "=")
		return key == mcp.BearerTokenEnvKey && value != ""
	})
}

// hasUntypedCredential reports an entry with no value yet: empty, or a recipe's "${KEY}".
func hasUntypedCredential(env []string) bool {
	return slices.ContainsFunc(env, func(entry string) bool {
		key, value, _ := strings.Cut(entry, "=")
		return value == "" || value == "${"+key+"}"
	})
}

// removePreparedEnv drops the environment an install materialised for name. It is best-effort
// on purpose: the server is already out of the registry when this runs, and a directory that
// could not be deleted must not turn a successful removal into a failure. Nothing else reads
// AURA_MCP_ENV_DIR, so the alternative is an orphan nobody ever collects (audit A6).
func removePreparedEnv(cfg *config.Config, name string) error {
	return execPreparer(cfg).Remove(name)
}

// describePreparation is the one operator-facing line an install prints about its environment.
// A passthrough says so rather than staying silent: "nothing was prepared" is information the
// operator needs to read the next failure.
func describePreparation(rep mcpenv.Report) string {
	if !rep.Prepared {
		return "no environment prepared (the command is launched as declared)"
	}
	return fmt.Sprintf("%s environment prepared in %s (%s -> %s)", rep.Ecosystem, rep.Dir, rep.Package, rep.Entrypoint)
}
