package main

// `aura memory <verb>` is the operator path into the managed memory sidecar.
// It opens the sidecar over streamable-HTTP and calls the RAW `memory_*` MCP tools
// directly, bypassing the agent loop. This is the deliberate, explicit write +
// pull-on-demand recall surface (D-01/D-02/D-03): writes happen only when an operator
// invokes a write verb — never via passive every-turn extraction. The `memory__`
// namespace belongs to the agent registry/bridge, NOT this wire-level call, so every
// dispatched tool name is the RAW wire name (e.g. `memory_search`, not
// `memory__memory_search`).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

const memoryServerName = "memory"

// memoryUsage mirrors the ArcadeDB memory MCP surface, one verb per tool.
const memoryUsage = "usage: aura memory {search <query> [--as-of <RFC3339>]|" +
	"facts <entity> [predicate] [--as-of <RFC3339>]|entities [--limit <n>]|digest|" +
	"remember <subject> <predicate> <object> <statement> [--subject-kind <kind>] [--object-kind <kind>] [--supersedes] [--run <id>]|" +
	"merge <duplicate> <survivor>|" +
	"forget [--entity <name>] [--subject <s> --predicate <p> --object <o>] [--run <id>] [--apply]|" +
	"reembed [--all]|schema}"

func runMemory(args []string) {
	ctx, err := withOperatorIdentity(cliInvocationContext)
	if err == nil {
		err = runMemoryCommand(ctx, args, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprintln(os.Stderr, memoryUsage)
		os.Exit(1)
	}
}

// withOperatorIdentity resolves the current operator from Postgres and places that
// identity on the context before any owner-scoped memory or document call.
func withOperatorIdentity(ctx context.Context) (context.Context, error) {
	cfg := config.LoadDB()
	pool, err := db.Open(ctx, &cfg.DB)
	if err != nil {
		return nil, fmt.Errorf("resolving the operator identity needs Postgres: %w", err)
	}
	defer pool.Close()
	identityID, err := identityctx.OperatorIdentity(ctx, pool)
	if err != nil {
		return nil, err
	}
	return identityctx.WithIdentityID(ctx, identityID), nil
}

func runMemoryCommand(ctx context.Context, args []string, out io.Writer) error {
	call, err := memoryCallFor(args, time.Now().UTC())
	if err != nil {
		return err
	}
	if call.run != "" {
		ctx = tools.WithRequestID(ctx, call.run)
	}
	return callMemoryTool(ctx, call.tool, call.args, out)
}

// memoryCall is one `aura memory` invocation as it goes on the wire: the RAW tool, its
// arguments and, for a write, the run the actor headers name. cli_contract_test.go checks
// every verb's arguments against the schema the server publishes.
type memoryCall struct {
	run  string
	tool string
	args map[string]any
}

func memoryCallFor(args []string, now time.Time) (memoryCall, error) {
	if len(args) == 0 {
		return memoryCall{}, fmt.Errorf("%s", memoryUsage)
	}
	verb, rest := args[0], args[1:]
	var run string
	if verb == "remember" {
		run = memoryRememberRun(&rest, now)
	}
	tool, toolArgs, err := memoryVerbToTool(verb, rest)
	if err != nil {
		return memoryCall{}, err
	}
	return memoryCall{run: run, tool: tool, args: toolArgs}, nil
}

// memoryVerbToTool maps an `aura memory <verb>` to its RAW `memory_*` wire tool name
// plus the call arguments built from the CLI positional args. It is ONE VERB PER TOOL
// on purpose: every advertised verb must map to a live MCP tool.
//
// Arbitrary graph queries are deliberately absent; graph_schema provides bounded
// schema inspection without exposing an unscoped read surface.
func memoryVerbToTool(verb string, args []string) (string, map[string]any, error) {
	switch verb {
	case "search":
		q, err := arg(args, 0, "search", "<query>")
		if err != nil {
			return "", nil, err
		}
		call := map[string]any{"query": q}
		if asOf := takeFlag(&args, "--as-of"); asOf != "" {
			call["as_of"] = asOf
		}
		return "memory_search", call, nil
	case "facts":
		entity, err := arg(args, 0, "facts", "<entity> [predicate]")
		if err != nil {
			return "", nil, err
		}
		call := map[string]any{"entity": entity}
		if asOf := takeFlag(&args, "--as-of"); asOf != "" {
			call["as_of"] = asOf
		}
		if predicate := argOr(args, 1); predicate != "" {
			call["predicate"] = predicate
		}
		return "memory_facts_about", call, nil
	case "entities":
		return memoryEntitiesArgs(args)
	case "digest":
		return "memory_digest", map[string]any{}, nil
	case "remember":
		return memoryRememberArgs(args)
	case "merge":
		return memoryMergeArgs(args)
	case "forget":
		return memoryForgetArgs(args)
	case "reembed":
		// A same-space repair (tool_memory_maintenance.go), not the answer to a model or
		// route change: the daemon's scheduled pass re-embeds all memory on its own.
		return "memory_reembed", map[string]any{"all": takeBoolFlag(&args, "--all")}, nil
	case "schema":
		return "graph_schema", map[string]any{}, nil
	default:
		return "", nil, fmt.Errorf("unknown memory verb %q\n%s", verb, memoryUsage)
	}
}

// memoryRememberRun takes remember's --run, else today's cliRunID. It travels as the
// call's actor, in the headers the bridge sends (mcptools.ActorHeaderFunc): since D-10 the
// write schema has no field for a run, and a run_id in the arguments failed every
// remember (measured 2026-10-31).
func memoryRememberRun(args *[]string, now time.Time) string {
	if run := takeFlag(args, "--run"); run != "" {
		return run
	}
	return cliRunID(now)
}

// memoryRememberArgs builds the one write the surface has. The statement is a
// separate argument rather than derived from the triple because it is what gets
// indexed and searched, and a restated triple retrieves badly. The source is empty
// but required: its memory_ids name retrieved memories, which a hand-typed fact has none of.
func memoryRememberArgs(args []string) (string, map[string]any, error) {
	supersedes := takeBoolFlag(&args, "--supersedes")
	subjectKind := takeFlag(&args, "--subject-kind")
	objectKind := takeFlag(&args, "--object-kind")
	if len(args) < 4 {
		return "", nil, fmt.Errorf(
			"memory remember requires <subject> <predicate> <object> <statement> [--subject-kind <kind>] [--object-kind <kind>] [--supersedes] [--run <id>]")
	}
	call := map[string]any{
		"subject":    args[0],
		"predicate":  args[1],
		"object":     args[2],
		"statement":  strings.Join(args[3:], " "),
		"supersedes": supersedes,
		"source":     map[string]any{},
	}
	if subjectKind != "" {
		call["subject_kind"] = subjectKind
	}
	if objectKind != "" {
		call["object_kind"] = objectKind
	}
	return "memory_upsert_fact", call, nil
}

// cliRunID groups a day's hand-typed facts under one run.
//
// The source run lets an operator remove everything a manual entry run produced.
// A day is the granularity that makes the undo discoverable: `aura memory forget --run
// cli-2026-08-02` reverses a session of manual entry, and an operator can type that id
// from memory. Per-invocation would be more precise and completely undiscoverable.
// --run overrides it when a caller wants its own grouping (a rescue, an import).
func cliRunID(now time.Time) string { return "cli-" + now.Format("2006-01-02") }

func memoryMergeArgs(args []string) (string, map[string]any, error) {
	if len(args) < 2 {
		return "", nil, fmt.Errorf("memory merge requires <duplicate> <survivor>")
	}
	return "memory_merge_entities", map[string]any{
		"source": args[0],
		"target": args[1],
	}, nil
}

// memoryForgetArgs defaults to a DRY RUN. Forgetting is the one irreversible act
// on this surface — an upsert supersedes and a merge moves facts, but forget
// destroys — so the operator opts IN to it with --apply.
func memoryForgetArgs(args []string) (string, map[string]any, error) {
	apply := takeBoolFlag(&args, "--apply")
	call := map[string]any{"dry_run": !apply}
	for _, spec := range []struct{ flag, key string }{
		{"--entity", "entity"},
		{"--subject", "subject"},
		{"--predicate", "predicate"},
		{"--object", "object"},
	} {
		if v := takeFlag(&args, spec.flag); v != "" {
			call[spec.key] = v
		}
	}
	if run := takeFlag(&args, "--run"); run != "" {
		call["source"] = map[string]any{"run_id": run}
	}
	if len(call) == 1 {
		return "", nil, fmt.Errorf(
			"memory forget needs something to match: --entity, a --subject/--predicate/--object triple, or --run")
	}
	return "memory_forget", call, nil
}

// takeFlag removes "--name value" from args and returns the value. It rebinds args to a copy,
// never writing through it: the caller's array can be a table shared by parallel tests.
// memoryEntitiesArgs lets an export reach the server's cap rather than the tool's default of 50.
func memoryEntitiesArgs(args []string) (string, map[string]any, error) {
	call := map[string]any{}
	if raw := takeFlag(&args, "--limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 {
			return "", nil, fmt.Errorf("entities --limit must be a positive integer, got %q", raw)
		}
		call["limit"] = limit
	}
	return "memory_entities", call, nil
}

func takeFlag(args *[]string, name string) string {
	for i, a := range *args {
		if a == name && i+1 < len(*args) {
			value := (*args)[i+1]
			*args = slices.Delete(slices.Clone(*args), i, i+2)
			return value
		}
	}
	return ""
}

func takeBoolFlag(args *[]string, name string) bool {
	for i, a := range *args {
		if a == name {
			*args = slices.Delete(slices.Clone(*args), i, i+1)
			return true
		}
	}
	return false
}

// callMemoryTool resolves the managed memory sidecar, opens it over streamable-HTTP,
// and calls the RAW tool name directly — the same shape as mcp_tools.go's managed
// open path. A 20s timeout fails fast on a dead sidecar (T-15-03-03) instead of hanging.
func callMemoryTool(ctx context.Context, tool string, args map[string]any, out io.Writer) error {
	text, err := callMemoryToolText(ctx, tool, args)
	if err != nil {
		return err
	}
	return writeln(out, text)
}

// sharedMemoryServerName is the managed server that is the shared memory, under whatever name its
// recipe was installed.
func sharedMemoryServerName() (string, error) {
	_, policies, err := mcpRuntimeSet()
	if err != nil {
		return "", err
	}
	for _, name := range slices.Sorted(maps.Keys(policies)) {
		if mcp.IsSharedAdminGoverned(policies[name]) {
			return name, nil
		}
	}
	return "", errors.New("the memory MCP server is not configured or is disabled")
}

// openMemoryMCP resolves the managed memory sidecar and opens ONE connection to it. The
// returned session carries its MCP session across every call until Close, so a
// caller with several writes to make (the onboarding seed) handshakes once instead of
// once per write (Amendment #95). The caller owns the Close.
func openMemoryMCP(ctx context.Context) (*sdkmcp.ClientSession, error) {
	server, ok, err := effectiveManagedMCPServer(memoryServerName)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("memory MCP server is not configured or is disabled; the managed %q recipe must be mounted", memoryServerName)
	}
	return openManagedMCPSession(ctx, memoryServerName, server)
}

// callMemoryToolText is the text-returning core of callMemoryTool (shared with the
// runner's L4 archival-recall seam, serve_adapters.go). It opens the managed memory
// sidecar for ONE call of the RAW tool name and returns the tool's text result. A 20s
// timeout fails fast on a dead sidecar (T-15-03-03).
func callMemoryToolText(ctx context.Context, tool string, args map[string]any) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	session, err := openMemoryMCP(callCtx)
	if err != nil {
		return "", err
	}
	defer func() { _ = session.Close() }()
	// The identity requirement is checked again at dispatch. The session opened
	// above restores the OAuth grant for that same identity.
	return callSessionText(callCtx, session, memoryServerName, tool, args)
}

func arg(args []string, i int, verb, placeholder string) (string, error) {
	if i >= len(args) || strings.TrimSpace(args[i]) == "" {
		return "", fmt.Errorf("memory %s requires %s", verb, placeholder)
	}
	return args[i], nil
}

func argOr(args []string, i int) string {
	if i >= len(args) {
		return ""
	}
	return args[i]
}
