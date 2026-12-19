// Aura entry point. Sub-commands:
//
//	aura serve              — run the long-lived agent runtime (default in production)
//	aura shell              — interactive REPL against the agent loop
//	aura agent dry-run      — drive a mock LoopAgent through the Budget tree, one Event per JSON line (SC#4)
//	aura web <sub>          — web tooling: doctor (SearXNG reachability) | tool web_search/web_fetch '<json>'
//	aura doctor             - aggregate runtime dependency health check
//	aura tools              — print the tool manifest (active + deferred)
//	aura db <sub>           — Postgres lifecycle (migrate|ping|status|reset)
//	aura identity <sub>     — identity + capability_grants (list|get|grant|revoke)
//	aura gateway grants     — durable "always approve" gateway grants (list|revoke)
//	aura paused-states <sub>— HITL pause escape hatch (list|purge --before <ISO> --confirm)
//	aura chat <sub>         — multi-thread conversation REPL (list|new|resume|archive|unarchive|delete|rename|search)
//	aura version            — print build metadata (version, commit, build date)
//
// Tabula-rasa scaffold: `tools`, `agent`, `db`, `chat`, `shell`, and
// `serve` are wired through the real runtime composition roots. The Phase-1
// `aura chat` stub + concrete Loop were removed in Slice 0.9 (Plan 02-07);
// `aura chat` returned in Phase 3 wired to a real LlmAgent.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
	"github.com/chetto1983/aura/internal/swarm"
	"github.com/chetto1983/aura/internal/web"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

func main() {
	_ = godotenv.Load()
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}
	preparedCtx, preparedArgs, err := prepareCLIIdempotency(context.Background(), os.Args[1:], os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	cliInvocationContext = preparedCtx
	os.Args = append([]string{os.Args[0]}, preparedArgs...)
	if os.Getenv(cliIdempotencyChildEnv) != "1" {
		if handled, exitCode := executeCLIIdempotentParent(preparedCtx, preparedArgs, os.Stdout, os.Stderr); handled {
			os.Exit(exitCode)
		}
	}
	switch os.Args[1] {
	case "tools":
		printTools(os.Args[2:])
	case "mcp":
		runMCPDispatch(os.Args[2:])
	case "memory":
		runMemory(os.Args[2:])
	case "agent":
		runAgent(os.Args[2:])
	case "swarm-demo":
		runSwarmDemo(os.Args[2:])
	case "web":
		runWeb(os.Args[2:])
	case "doctor":
		runDoctor(os.Args[2:])
	case "db":
		runDB(os.Args[2:])
	case "objectstore":
		runObjectStore(os.Args[2:])
	case "docs":
		runDocs(os.Args[2:])
	case "identity":
		runIdentity(os.Args[2:])
	case "gateway":
		runGateway(os.Args[2:])
	case "paused-states":
		runPausedStates(os.Args[2:])
	case "task":
		runTask(os.Args[2:])
	case "retention":
		runRetention(os.Args[2:])
	case "skills":
		runSkills(os.Args[2:])
	case "pack":
		runPack(os.Args[2:])
	case "chat":
		runChat(os.Args[2:])
	case "cache-stats":
		runCacheStats(os.Args[2:])
	case "mail-watch":
		runMailWatch(os.Args[2:])
	case "mail-alert":
		runMailAlert(os.Args[2:])
	case "cache-audit": // hidden — runtime KV-prefix invariant gate (D-06); not in usage()
		runCacheAudit(os.Args[2:])
	case "config":
		runConfig(os.Args[2:])
	case "version", "--version", "-v":
		runVersion()
	case "serve":
		runServe(os.Args[2:])
	case "shell":
		runShell(os.Args[2:])
	case "toolpipe": // hidden — non-LLM tool-layer latency harness (NDJSON stdin); not in usage()
		runToolPipe(os.Args[2:])
	default:
		usage()
		os.Exit(1)
	}
}

// runMCPDispatch opens a pool when the command mutates managed config or consumes an
// identity-scoped OAuth grant. Pure inventory commands remain pool-free. Under
// server_production a pool-open failure is fatal (MCPH-07's literal "audited OR
// disallowed" requirement — a production deploy may never fall back to an unaudited
// write); under every other profile a pool-open failure degrades to a nil pool with a
// stderr warning, and mcpWriteManagedConfig's own mcpPoolRequiredErr backstop applies the
// same profile gate a second time (defense in depth) before ever reaching an unaudited
// write.
func runMCPDispatch(args []string) {
	ctx := cliInvocationContext
	var pool *pgxpool.Pool
	if mcpCommandNeedsPool(args) {
		cfg := config.LoadDB()
		p, err := db.Open(ctx, &cfg.DB)
		if err != nil {
			if cfg.Profile == config.ProfileServerProduction {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "warning: mcp: could not open an audited database pool (%v); proceeding unaudited\n", err)
		} else {
			defer p.Close()
			pool = p
		}
	}
	runMCP(ctx, pool, args)
}

const topLevelUsage = "usage: aura {serve|shell|doctor|chat <sub>|config <sub>|identity <sub>|gateway grants <sub>|paused-states <sub>|task <sub>|retention <plan|apply>|skills <sub>|pack <list|show>|agent <sub>|swarm-demo|web <doctor|tool ...>|tools|mcp <sub>|memory <sub>|db <sub>|objectstore <sub>|docs <sub>|mail-watch <shadow|model>|mail-alert <probe|measure>|version}"

func usage() {
	fmt.Fprintln(os.Stderr, topLevelUsage)
}

// buildRegistry is the pool-free, box-free registry the manifest/fixture verbs use. The nil
// router is deliberate: these paths have no identity to key a box on, so a routed tool DENIES
// rather than reaching a filesystem that is nobody's.
func buildRegistry() *tools.Registry {
	cfg := config.LoadDB()
	return buildBaseRegistry(cfg, nil)
}

// buildBaseRegistry is the shared composition root for every boot path. ts is the
// live scheduler store the deferred `task` tool persists against (D-11): serve/
// chat inject the cronTaskStore over the open pool; the pool-free manifest paths
// (`aura tools`, buildRegistry) pass nil — the tool still registers (its Spec needs no
// store) so the manifest lists it, and an Execute without a store would error loudly.
func buildBaseRegistry(cfg *config.Config, ts *cronTaskStore) *tools.Registry {
	reg, _ := buildBaseRegistryWithHandles(cfg, ts, nil)
	return reg
}

// buildBaseRegistryWithHandles threads sandboxRouter onto every box-capable tool (shell_exec, the
// four file tools, send_file, document_open) so their work happens INSIDE the caller's per-identity
// box on EVERY profile (plan 37-07). A nil router — the pool-free `aura tools`/manifest paths, which
// build the tools to read their Specs and never Execute — is not a host-direct mode: Route denies,
// and so does every tool holding it. web_fetch / web_search are deliberately NEVER routed (D-11 —
// they stay host-side, already SSRF-guarded).
func buildBaseRegistryWithHandles(
	cfg *config.Config,
	ts *cronTaskStore,
	sandboxRouter *usersandbox.SandboxRouter,
) (*tools.Registry, runtimeToolHandles) {
	handles := runtimeToolHandles{
		// The background registry carries the SAME sandboxRouter the synchronous tools do (37-09):
		// shell_exec starts background jobs in the box via startBox, and a nil router (the
		// pool-free manifest paths) denies them like every other routed call.
		BackgroundShells: tools.NewBackgroundShells(sandboxRouter),
		BackgroundCalls:  tools.NewBackgroundCalls(),
	}
	reg := tools.NewRegistry()
	reg.Register(tools.TextResponse{})
	reg.Register(&tools.ToolSearch{
		Registry: reg,
	})
	reg.Register(&tools.ReadToolOutput{})
	reg.Register(tools.CurrentTime{Location: tools.LocationOrUTC(cfg.Timezone)})
	reg.Register(tools.AskUser{}) // HITL pause primitive — the LLM must see ask_user in the live manifest
	reg.Register(newTaskTool(ts, newSchedulerNotifier(cfg, reg), cfg.Timezone, reg))
	reg.Register(newBoardTool(taskStorePool(ts)))
	// The watch's service needs the scheduler, the PIM client and the auth service, all of which
	// serve boot builds later: serve_pimwatch.go binds it, and every other path has no watch.
	handles.MailWatch = &tools.MailWatchTool{}
	reg.Register(handles.MailWatch)
	reg.Register(&tools.TodoTool{}) // working-memory scratchpad (Claude Code's TodoWrite), session-scoped

	// ONE non-deferred skill tool; manifest rides in its Description (D-05/D-06). When
	// a live pool is available (serve/chat boot, ts!=nil) the write actions are wired to
	// the durable, gated Writer (11-05); the pool-free manifest path (`aura tools`) gets
	// a read-only tool whose write actions error loudly.
	handles.SkillManage, handles.Pack = registerSkillTools(reg, cfg, taskStorePool(ts))
	// mcp_server is bound at serve boot to the cockpit's MCP write provider (bindMCPServerTool).
	handles.MCPServer = &tools.MCPServerTool{}
	reg.Register(handles.MCPServer)
	webEngine := web.NewClient(cfg)
	// web_fetch / web_search are DELIBERATELY NOT routed into the box (D-11): they stay host-side,
	// already SSRF-guarded — passing sandboxRouter here would be a scope error.
	reg.Register(&tools.WebSearch{Engine: webEngine})
	reg.Register(&tools.WebFetch{Engine: webEngine}) // manifest auto-sorts (web_fetch < web_search); never hand-order
	// document_search is the library index: it returns DOCUMENTS, and the agent
	// opens the one it wants with document_open. Registered unconditionally so the
	// manifest always lists it (Spec reads no dependency); with no pool it fails
	// loudly at call time rather than being silently absent, which is how the
	// upload->chat regression happened once already.
	handles.Documents = newDocumentLibrary(taskStorePool(ts), cfg)
	documentSearch := &tools.DocumentSearch{Library: handles.Documents}
	if fields := newRuntimeDocumentFields(cfg, "document_search"); fields != nil {
		documentSearch.Fields = fields
	}
	reg.Register(documentSearch)
	// shell_exec is the full terminal — THE execution surface — and it runs inside the caller's
	// per-identity box, never on the host. No tool below is given the HOST workspace root: every one
	// of them resolves against the box's own /workspace, which is where the agent's files live.
	handles.ShellExec = &tools.ShellExec{
		Background: handles.BackgroundShells,
		Router:     sandboxRouter,
		// A `npx skills add` typed here is answered by the SAME installer skill_manage uses,
		// on the host, instead of succeeding into a box directory nothing loads (measured
		// 2026-08-31 and 2026-09-04 by driving the real agent).
		InstallHook: skillInstallHook(handles.SkillManage),
	}
	reg.Register(handles.ShellExec)
	// shell_poll / shell_kill mirror Claude Code's BashOutput / KillBash: read new
	// output from, and terminate, a background shell_exec job. The pointers
	// are retained on handles (VERIF-7) so serve boot can wire .Caps to the live capability
	// store (D-18 admin cross-session recovery); .Caps stays nil here so the pool-free
	// manifest paths keep the owner-only fail-closed default.
	sp := &tools.ShellPoll{Shells: handles.BackgroundShells}
	sk := &tools.ShellKill{Shells: handles.BackgroundShells}
	handles.ShellPoll = sp
	handles.ShellKill = sk
	reg.Register(sp)
	reg.Register(sk)
	// tool_poll reads, once, a call the agent loop moved to the background, for every tool
	// shell_exec's own promotion does not cover (prd.md §15).
	reg.Register(&tools.ToolPoll{Calls: handles.BackgroundCalls})
	// Claude-Code-style file ergonomics over the box's filesystem — a Go port of hermes-agent's
	// four file_tools.py tools (read_file/write_file/patch/search_files, replacing the prior
	// fs_read/fs_write/fs_edit/fs_grep/fs_glob five). The skills-library fence (#54 / D-43)
	// travels with them as a box-relative rule over the materialized /skills mount, so it needs
	// no configured directory: write_file/patch refuse to write there and the gated
	// skill-authoring flow cannot be bypassed.
	reg.Register(&tools.ReadFile{Router: sandboxRouter})
	reg.Register(&tools.WriteFile{Router: sandboxRouter})
	reg.Register(&tools.Patch{Router: sandboxRouter})
	reg.Register(&tools.SearchFiles{Router: sandboxRouter})
	// send_file hands a file from the box's /workspace to the user as an attachment (D-05/D-06).
	// The agent loop lifts its artifact Meta onto the AG-UI ArtifactDelta the channel renders.
	sf := &tools.SendFile{Router: sandboxRouter}
	handles.SendFile = sf
	reg.Register(sf)
	handles.mediaToolHandles = registerMediaTools(reg)
	// document_index / document_describe were DELETED (2026-08-07): with the ingest bucket as the
	// source of truth, "indexing" a workspace file is not an agent action any more — putting the
	// file in the bucket is, and that is a pipeline concern, not a tool call. document_open is
	// unchanged and needs a live Postgres pool: it walks a retrieval hit's document id back
	// through the catalog to the asset and streams the ORIGINAL file into the BOX's
	// /workspace/documents/ — hence the router rather than the host workspace root, so the path it
	// reports is the one the agent's own shell_exec and read_file can then open. Retrieval answers
	// "what does it say"; a spreadsheet question is usually "how many", which no chunk contains at
	// any relevance — so the agent gets the file and computes.
	if pool := taskStorePool(ts); pool != nil {
		reg.Register(&tools.DocumentOpen{
			Documents: newRuntimeDocumentOpener(cfg, pool),
			Router:    sandboxRouter,
		})
	}
	// swarm_spawn registers into the PARENT registry ONLY (D-08/D-10): workers receive
	// the Without(parent, "swarm_spawn") clone the adapter derives per child, never the
	// tool itself, so a worker cannot recursively fan out. It is Deferred:true, so it
	// does NOT satisfy the >=1-non-deferred guard (Pitfall 6) — the non-deferred
	// built-ins above keep reg.Validate() green. The adapter resolves the live parent
	// budget/registry/client/llmCfg/convID off the tool-call ctx (agent.WithSwarmContext).
	swarmAdapter := swarm.NewRunnerAdapter(*cfg)
	automaticDelegation := cfg.AGUIRun.Detach && cfg.AGUISteer.Enabled && taskStorePool(ts) != nil
	// SWARM-03/09: a top-level swarm_spawn call needs the durable delegation queue
	// (aura.ingestion_jobs, job_type=swarm_delegation) to background instead of
	// blocking the turn. Only wired when a real pool exists — the same nil-guard
	// DocumentOpen uses just above — so a pool-less boot (tests, some CLI paths)
	// keeps the synchronous path byte-for-byte unchanged (RunnerAdapter.Enqueuer stays
	// nil, and swarm.Run's background branch is a strict no-op without it).
	if pool := taskStorePool(ts); pool != nil {
		swarmAdapter.Enqueuer = &swarm.DelegationEnqueuer{
			Store:      documents.NewPostgresIngestionJobStore(pool),
			WakeParent: automaticDelegation,
		}
	}
	reg.Register(&tools.SwarmSpawn{Runner: swarmAdapter, WakeParent: automaticDelegation, Caps: tools.SwarmCaps{
		MaxGoals:      cfg.MaxSwarmGoals,
		MaxConcurrent: cfg.MaxSwarmConcurrent,
		ChildIdleSec:  cfg.SwarmChildIdleSec,
		// MaxDepth: AURA_SWARM_MAX_DEPTH, exported by internal/swarm for exactly
		// this render (see swarm.MaxDepth's own doc comment on why it stays out
		// of the Tier A/B knob registry).
		MaxDepth: swarm.MaxDepth(),
	}})
	// swarm_status is SWARM-10's missing leg (51-11 Task 4, 51-UX-ENVELOPE-RESEARCH.md
	// §G3): reads the durable job row plus the transcript tail, so it needs the SAME
	// pool DocumentOpen/the delegation enqueuer above already gate on -- a pool-less
	// boot registers nothing, matching every other Postgres-backed tool here.
	if pool := taskStorePool(ts); pool != nil {
		reg.Register(&tools.SwarmStatus{Reader: swarmStatusAdapter{
			store:   documents.NewPostgresIngestionJobStore(pool),
			runDir:  cfg.RunDir,
			maxJobs: cfg.MaxSwarmGoals,
		}, WakeParent: automaticDelegation})
	}
	// D-10: fail closed at boot if no actionable tool exists (excluding tool_search).
	// This is the shared composition root — buildRegistry and buildRegistryWithMCP
	// both delegate here, so the guard covers every boot path.
	if err := reg.Validate(); err != nil {
		fmt.Fprintln(os.Stderr, "registry:", err)
		os.Exit(1)
	}
	return reg, handles
}

type skillManageCapabilityChecker interface {
	HasCapability(context.Context, string, string) (bool, error)
}

func wireSkillManageCapability(handles *runtimeToolHandles, caps skillManageCapabilityChecker) {
	if handles == nil || handles.SkillManage == nil {
		return
	}
	handles.SkillManage.Caps = caps
}

// printTools renders the live manifest. With --json it dumps the full specs instead
// of the human summary: the adaptive tool-discovery dataset has to derive its expected
// labels from the running registry rather than have them hand-typed, which is exactly
// how the frozen benchmark ended up naming tools that do not exist.
func printTools(args []string) {
	asJSON := false
	for _, a := range args {
		if a == "--json" {
			asJSON = true
			continue
		}
		fmt.Fprintln(os.Stderr, "usage: aura tools [--json]")
		os.Exit(1)
	}
	// Pool-free manifest path: printing Specs never calls Execute, so a nil router costs nothing
	// and saves this verb a Docker dial. Were a tool ever executed from here it would DENY, which
	// is the right answer for a path with no identity and no box.
	reg, _, closers, err := buildRegistryWithMCP(context.Background(), config.LoadDB(), nil, nil, nil, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mcp:", err)
		os.Exit(1)
	}
	defer func() { _ = closeMCPServers(closers) }()
	if !asJSON {
		fmt.Print(reg.RenderText())
		return
	}
	payload, err := reg.RenderJSON()
	if err != nil {
		fmt.Fprintln(os.Stderr, "tools --json:", err)
		os.Exit(1)
	}
	fmt.Println(string(payload))
}
