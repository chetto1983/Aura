package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

// recordingMemoryMCPServer is a streamable-HTTP MCP fake (modeled on
// managed_mount_test.go's httpMCPServer) that completes initialize/tools/list and,
// for tools/call, records the requested RAW tool name and returns a deterministic
// text result. It is the unit-tier stand-in for the live agent-memory sidecar — the
// real seed/read + reasoning-trace round-trip lives in 15-04's memory_integration tier.
// initializes/deletes pin Amendment #98.1's authenticated stateless transport:
// one transport initializes once for a whole submission, receives no session ID,
// and therefore emits no session DELETE.
type recordingMemoryMCPServer struct {
	*httptest.Server
	mu          sync.Mutex
	lastTool    string
	lastArgs    map[string]any
	lastMeta    map[string]any
	lastActor   [2]string
	cannedTxt   string
	initializes int
	deletes     int
}

func newRecordingMemoryMCPServer(t *testing.T) *recordingMemoryMCPServer {
	t.Helper()
	rec := &recordingMemoryMCPServer{cannedTxt: "canned-memory-result"}
	rec.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			rec.mu.Lock()
			rec.deletes++
			rec.mu.Unlock()
			w.WriteHeader(http.StatusOK)
			return
		}
		// The SDK opens a standalone SSE stream with a bodiless GET on a
		// pre-2026-07-28 negotiated protocol (this fixture negotiates 2025-06-18)
		// unless DisableStandaloneSSE is set. This fixture is request/response
		// only, and the stream is optional per the spec, so decline it — decoding
		// a body that was never sent is what made this fixture report "decode
		// request: EOF" once memory.go's CLI path moved onto the SDK client
		// (mirrors newMCPHTTPTestServerWithTools's identical fix, mcp_status_test.go).
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		switch req.Method {
		case "server/discover":
			// Legacy-only fixture: an error response (any non-modern error)
			// triggers the SDK's documented fallback to initialize
			// (go-sdk@v1.7.0 mcp/client.go:371-377) rather than a test failure.
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error":   map[string]any{"code": -32601, "message": "method not found"},
			}); err != nil {
				t.Errorf("encode discover error: %v", err)
			}
		case "initialize":
			rec.mu.Lock()
			rec.initializes++
			rec.mu.Unlock()
			writeMemoryRPC(t, w, req.ID, mcpInitializeResult("2025-06-18", "memory-test"))
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			writeMemoryRPC(t, w, req.ID, map[string]any{"tools": []map[string]any{}})
		case "tools/call":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
				Meta      map[string]any `json:"_meta"`
			}
			if err := json.Unmarshal(req.Params, &params); err != nil {
				t.Errorf("decode tools/call params: %v", err)
			}
			rec.mu.Lock()
			rec.lastTool = params.Name
			rec.lastArgs = params.Arguments
			rec.lastMeta = params.Meta
			rec.lastActor = [2]string{r.Header.Get("X-Aura-Actor-Run-Id"), r.Header.Get("X-Aura-Actor-Role")}
			rec.mu.Unlock()
			writeMemoryRPC(t, w, req.ID, map[string]any{
				"content": []map[string]any{{"type": "text", "text": rec.cannedTxt}},
			})
		default:
			t.Errorf("unexpected method %q", req.Method)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	t.Cleanup(rec.Close)
	return rec
}

func (rec *recordingMemoryMCPServer) tool() string {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return rec.lastTool
}

func (rec *recordingMemoryMCPServer) args() map[string]any {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return rec.lastArgs
}

func (rec *recordingMemoryMCPServer) meta() map[string]any {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return rec.lastMeta
}

// writeMemoryRPC runs on httptest handler goroutines — t.Fatalf is illegal off the
// test goroutine (it would leak the handler), so failures report via t.Errorf (WR-05).
func writeMemoryRPC(t *testing.T, w http.ResponseWriter, id *int64, result any) {
	t.Helper()
	raw, err := json.Marshal(result)
	if err != nil {
		t.Errorf("marshal result: %v", err)
		http.Error(w, "marshal", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  json.RawMessage(raw),
	}); err != nil {
		t.Errorf("encode rpc: %v", err)
	}
}

// withMemoryServerAt writes a managed config that points the `memory` managed server
// at url as a streamable_http server, so effectiveManagedMCPServer("memory") resolves
// to the fake transport (RemoteHTTP trust is inferred for a streamable_http server, so
// it is runnable, not blocked).
func withMemoryServerAt(t *testing.T, url string) {
	t.Helper()
	withMemoryServerNamedAt(t, memoryServerName, url)
}

// withMemoryServerNamedAt mounts the shared memory recipe under name, as an operator who installed
// it as something else has it.
func withMemoryServerNamedAt(t *testing.T, name, url string) {
	t.Helper()
	t.Setenv(
		"AURA_AGENT_MEMORY_MCP_AUTH_SECRET",
		"memory-command-test-secret-that-is-at-least-32-bytes",
	)
	withMemoryMCPRegistry(t)
	doc := mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		name: {
			Type:   mcp.ServerTypeStreamableHTTP,
			URL:    url,
			Source: "recipe:memory",
			Trust:  mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe},
		},
	}}
	seedMCPRegistry(t, doc)
}

// scopedCtx carries an identity the way runMemory's withOperatorIdentity does in
// production. Without it every call fails on scoping, which would make the negative cases
// below pass for the wrong reason.
func scopedCtx() context.Context {
	return identityctx.WithIdentityID(context.Background(), "11111111-1111-4111-8111-111111111111")
}

func TestMemoryVerbMapping(t *testing.T) {
	rec := newRecordingMemoryMCPServer(t)
	withMemoryServerAt(t, rec.URL)

	cases := []struct {
		name     string
		args     []string
		wantTool string
		argKey   string
		argVal   string
	}{
		{"search", []string{"search", "mario rossi"}, "memory_search", "query", "mario rossi"},
		{"search-as-of", []string{"search", "mario", "--as-of", "2026-01-01T00:00:00Z"}, "memory_search", "as_of", "2026-01-01T00:00:00Z"},
		{"facts", []string{"facts", "Mario Rossi"}, "memory_facts_about", "entity", "Mario Rossi"},
		{"facts-predicate", []string{"facts", "Mario Rossi", "lives_in"}, "memory_facts_about", "predicate", "lives_in"},
		{"facts-as-of", []string{"facts", "Mario Rossi", "--as-of", "2026-01-01T00:00:00Z"}, "memory_facts_about", "as_of", "2026-01-01T00:00:00Z"},
		{"entities", []string{"entities"}, "memory_entities", "", ""},
		{"digest", []string{"digest"}, "memory_digest", "", ""},
		{"remember", []string{"remember", "aura", "validates", "memory wiring", "Aura validates its memory wiring."}, "memory_upsert_fact", "statement", "Aura validates its memory wiring."},
		{"merge", []string{"merge", "M. Rossi", "Mario Rossi"}, "memory_merge_entities", "target", "Mario Rossi"},
		{"merge-source", []string{"merge", "M. Rossi", "Mario Rossi"}, "memory_merge_entities", "source", "M. Rossi"},
		{"forget-entity", []string{"forget", "--entity", "Mario Rossi"}, "memory_forget", "entity", "Mario Rossi"},
		{"forget-run", []string{"forget", "--run", "run-7"}, "memory_forget", "", ""},
		{"schema", []string{"schema"}, "graph_schema", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := runMemoryCommand(scopedCtx(), tc.args, &buf); err != nil {
				t.Fatalf("runMemoryCommand(%v): %v", tc.args, err)
			}
			if got := rec.tool(); got != tc.wantTool {
				t.Fatalf("verb %q dispatched tool %q, want RAW %q", tc.name, got, tc.wantTool)
			}
			if strings.HasPrefix(rec.tool(), "memory__") {
				t.Fatalf("verb %q dispatched a namespaced tool %q; expected RAW wire name", tc.name, rec.tool())
			}
			if !strings.Contains(buf.String(), rec.cannedTxt) {
				t.Fatalf("verb %q output %q missing canned result %q", tc.name, buf.String(), rec.cannedTxt)
			}
			if tc.argKey != "" {
				if got, _ := rec.args()[tc.argKey].(string); got != tc.argVal {
					t.Fatalf("verb %q arg %q = %q, want %q", tc.name, tc.argKey, got, tc.argVal)
				}
			}
		})
	}
}

// A relationship is just a fact now: subject, predicate, object. memory_create_relationship
// was its own tool on the previous sidecar and has no counterpart here, which is the
// point — one write verb instead of four that differed only in which node type they minted.
func TestMemoryRememberCarriesTheSupersedesFlag(t *testing.T) {
	t.Parallel()

	// Without the flag, an upsert ADDS. Both versions then stay valid at the same
	// instant and retrieval can return the stale one — the one trap the bitemporal
	// model introduces in exchange for the one it removes.
	tool, args, err := memoryRememberArgs([]string{"Mario", "KNOWS", "Luigi", "Mario knows Luigi."})
	if err != nil {
		t.Fatal(err)
	}
	if tool != "memory_upsert_fact" {
		t.Fatalf("tool = %q, want memory_upsert_fact", tool)
	}
	if args["supersedes"] != false {
		t.Fatalf("supersedes = %v, want false by default", args["supersedes"])
	}
	if args["subject"] != "Mario" || args["predicate"] != "KNOWS" || args["object"] != "Luigi" || args["statement"] != "Mario knows Luigi." {
		t.Fatalf("triple = %v %v %v, statement = %v; want each positional in its own field",
			args["subject"], args["predicate"], args["object"], args["statement"])
	}

	_, args, err = memoryRememberArgs([]string{"--supersedes", "Mario", "lives_in", "Bologna", "Mario lives in Bologna."})
	if err != nil {
		t.Fatal(err)
	}
	if args["supersedes"] != true {
		t.Fatal("--supersedes did not reach the call")
	}
}

func TestMemoryRememberCarriesEntityKinds(t *testing.T) {
	t.Parallel()
	_, args, err := memoryRememberArgs([]string{
		"--subject-kind", "Person", "--object-kind", "Location",
		"Mario", "lives_in", "Torino", "Mario lives in Torino.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if args["subject_kind"] != "Person" || args["object_kind"] != "Location" {
		t.Fatalf("entity kinds = %v/%v", args["subject_kind"], args["object_kind"])
	}
	if args["subject"] != "Mario" || args["statement"] != "Mario lives in Torino." {
		t.Fatalf("kind flags leaked into positional args: %#v", args)
	}
}

// TestMemoryRememberNamesItsRunInTheActorHeaders pins D-10 on the CLI (measured broken on
// 2026-10-31): the write schema's source takes memory_ids only, so a run_id in the arguments
// failed every remember. The run travels where the bridge sends it, in the actor headers, so
// `aura memory forget --run cli-<day>` can still reverse a day of manual entry.
func TestMemoryRememberNamesItsRunInTheActorHeaders(t *testing.T) {
	rec := newRecordingMemoryMCPServer(t)
	withMemoryServerAt(t, rec.URL)

	for _, tc := range []struct {
		name    string
		args    []string
		wantRun string
	}{
		{name: "today", args: []string{"remember", "Mario", "KNOWS", "Luigi", "Mario knows Luigi."}, wantRun: cliRunID(time.Now().UTC())},
		{name: "named", args: []string{"remember", "--run", "import-2026", "Mario", "KNOWS", "Luigi", "Mario knows Luigi."}, wantRun: "import-2026"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := runMemoryCommand(scopedCtx(), tc.args, io.Discard); err != nil {
				t.Fatalf("runMemoryCommand(%v): %v", tc.args, err)
			}
			rec.mu.Lock()
			args, actor := rec.lastArgs, rec.lastActor
			rec.mu.Unlock()
			if actor != [2]string{tc.wantRun, "parent"} {
				t.Errorf("actor headers = %v, want run %q as parent", actor, tc.wantRun)
			}
			if source, ok := args["source"].(map[string]any); !ok || len(source) != 0 {
				t.Errorf("source = %#v, want an empty object: the write schema has no run_id", args["source"])
			}
			if args["subject"] != "Mario" {
				t.Errorf("--run leaked into the positional args: subject = %v", args["subject"])
			}
		})
	}
}

// Only a write names an actor; a read or a forget's --run filter sends no actor header.
func TestMemoryReadsAndForgetsSendNoActor(t *testing.T) {
	rec := newRecordingMemoryMCPServer(t)
	withMemoryServerAt(t, rec.URL)

	for _, args := range [][]string{{"search", "mario"}, {"forget", "--run", "cli-2026-10-31"}} {
		if err := runMemoryCommand(scopedCtx(), args, io.Discard); err != nil {
			t.Fatalf("runMemoryCommand(%v): %v", args, err)
		}
		rec.mu.Lock()
		actor := rec.lastActor
		rec.mu.Unlock()
		if actor != [2]string{} {
			t.Errorf("%v sent actor headers %v, want none", args, actor)
		}
	}
}

func TestMemoryForgetRunUsesStructuredSource(t *testing.T) {
	t.Parallel()
	_, args, err := memoryForgetArgs([]string{"--run", "run-7"})
	if err != nil {
		t.Fatal(err)
	}
	if run := sourceRun(args); run != "run-7" {
		t.Fatalf("source run = %q, want run-7", run)
	}
}

func sourceRun(args map[string]any) string {
	source, _ := args["source"].(map[string]any)
	run, _ := source["run_id"].(string)
	return run
}

// Forgetting is the only irreversible act on this surface, so it must default to a
// dry run and require an explicit --apply.
func TestMemoryForgetIsADryRunUntilApplied(t *testing.T) {
	t.Parallel()

	_, args, err := memoryForgetArgs([]string{"--entity", "Mario Rossi"})
	if err != nil {
		t.Fatal(err)
	}
	if args["dry_run"] != true {
		t.Fatal("forget without --apply is not a dry run")
	}
	_, args, err = memoryForgetArgs([]string{"--entity", "Mario Rossi", "--apply"})
	if err != nil {
		t.Fatal(err)
	}
	if args["dry_run"] != false {
		t.Fatal("--apply did not clear dry_run")
	}
	// Matching nothing would sweep everything; it must be refused.
	if _, _, err := memoryForgetArgs([]string{"--apply"}); err == nil {
		t.Fatal("forget with no matcher was accepted")
	}
}

// memoryVerbCalls is shared by parallel tests, so taking a flag must not write into the caller's
// array: the race detector caught TestOnlyRememberNamesARun doing it under TestCLIVerbInventory.
func TestTakingAFlagLeavesTheCallersArgsAlone(t *testing.T) {
	t.Parallel()
	argv := []string{"subject", "--subject-kind", "person", "--supersedes", "object"}
	original := slices.Clone(argv)

	args := argv
	if got := takeFlag(&args, "--subject-kind"); got != "person" {
		t.Fatalf("takeFlag = %q", got)
	}
	if !takeBoolFlag(&args, "--supersedes") {
		t.Fatal("takeBoolFlag did not find its flag")
	}

	if want := []string{"subject", "object"}; !slices.Equal(args, want) {
		t.Fatalf("args = %v, want %v", args, want)
	}
	if !slices.Equal(argv, original) {
		t.Fatalf("the caller's slice became %v, was %v", argv, original)
	}
}

func TestMemoryVerbMappingNegativeCases(t *testing.T) {
	rec := newRecordingMemoryMCPServer(t)
	withMemoryServerAt(t, rec.URL)

	cases := []struct {
		name string
		args []string
	}{
		{"no-args", nil},
		{"unknown-verb", []string{"frobnicate"}},
		{"search-missing-query", []string{"search"}},
		{"facts-missing-entity", []string{"facts"}},
		{"remember-too-few", []string{"remember", "subject", "predicate", "object"}},
		{"merge-too-few", []string{"merge", "duplicate"}},
		// A forget that matches nothing would sweep everything, so it must be refused
		// rather than sent.
		{"forget-no-matcher", []string{"forget"}},
		{"forget-apply-no-matcher", []string{"forget", "--apply"}},
		// Verbs of the previous sidecar. They must fail as UNKNOWN rather than reach
		// a server that does not implement them.
		{"gone-context", []string{"context", "anything"}},
		{"gone-sessions", []string{"sessions"}},
		{"gone-conversation", []string{"conversation", "sess-1"}},
		{"gone-store-message", []string{"store-message", "sess-1", "user", "hi"}},
		{"gone-add-entity", []string{"add-entity", "Mario"}},
		{"gone-add-fact", []string{"add-fact", "a", "b", "c"}},
		{"gone-add-preference", []string{"add-preference", "ui", "dark"}},
		{"gone-get-entity", []string{"get-entity", "Mario"}},
		{"gone-relationship", []string{"relationship", "a", "KNOWS", "b"}},
		{"gone-update", []string{"update", "fact", "f-1", "object=x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := runMemoryCommand(scopedCtx(), tc.args, &buf); err == nil {
				t.Fatalf("args %v: expected non-nil error, got nil (output %q)", tc.args, buf.String())
			}
		})
	}
}

func TestMemoryNotConfigured(t *testing.T) {
	// Memory is default-on (15-02 inject-unless-disabled), so an empty managed
	// config still resolves the catalog recipe. The unresolvable state is an
	// explicit `aura mcp disable memory` (Enabled=false, D-09).
	withMemoryMCPRegistry(t)
	disabled := false
	doc := mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		memoryServerName: {
			Type:    mcp.ServerTypeStreamableHTTP,
			URL:     "http://127.0.0.1:1/mcp/",
			Source:  "recipe:memory",
			Trust:   mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe},
			Enabled: &disabled,
		},
	}}
	seedMCPRegistry(t, doc)
	var buf bytes.Buffer
	err := runMemoryCommand(scopedCtx(), []string{"search", "x"}, &buf)
	if err == nil {
		t.Fatalf("expected error when memory server is disabled")
	}
	if !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("error = %v, want a not-configured message", err)
	}
}

// TestCLIMemoryCallRequiresIdentity pins the fail-closed CLI guard. The remote
// subject belongs to the OAuth session opened from this context, never to tool
// arguments or proprietary metadata.
func TestCLIMemoryCallRequiresIdentity(t *testing.T) {
	t.Run("refuses to invent an identity when the context carries none", func(t *testing.T) {
		// This used to fall back to identityctx.LocalOperatorIdentity, which reads as
		// fail-closed and is not: first login retires that seed, so the CLI addressed a
		// deleted tenant while the cockpit used the enrolled one. `aura memory facts
		// Davide` answered 0 with three facts in the graph. Guessing an owner is the
		// failure, not the safety net.
		rec := newRecordingMemoryMCPServer(t)
		withMemoryServerAt(t, rec.URL)
		var buf bytes.Buffer
		err := runMemoryCommand(context.Background(), []string{"entities"}, &buf)
		if err == nil {
			t.Fatal("expected an error rather than a guessed owner")
		}
		if !strings.Contains(err.Error(), "no identity to scope to") {
			t.Fatalf("err = %v, want the no-identity-to-scope-to message", err)
		}
	})

	t.Run("uses the identity-scoped session without tenant data on the request", func(t *testing.T) {
		rec := newRecordingMemoryMCPServer(t)
		withMemoryServerAt(t, rec.URL)
		ctx := identityctx.WithIdentityID(context.Background(), "11111111-1111-4111-8111-111111111111")
		var buf bytes.Buffer
		if err := runMemoryCommand(ctx, []string{"entities"}, &buf); err != nil {
			t.Fatalf("runMemoryCommand: %v", err)
		}
		if aura, present := rec.meta()["aura"]; present {
			t.Fatalf("CLI memory call sent proprietary Aura metadata: %v", aura)
		}
		if _, ok := rec.args()["user_identifier"]; ok {
			t.Fatalf("user_identifier leaked into wire arguments: %#v", rec.args())
		}
	})
}

// A flag typed last, with no value after it, is not taken: the argument stays where the operator
// put it and the verb reports what is missing, instead of reading past the end of argv.
func TestATrailingFlagWithNoValueIsNotTaken(t *testing.T) {
	t.Parallel()
	args := []string{"mario", "--as-of"}
	if got := takeFlag(&args, "--as-of"); got != "" {
		t.Errorf("takeFlag = %q, want nothing for a flag with no value", got)
	}
	if len(args) != 2 || args[1] != "--as-of" {
		t.Errorf("args = %v, want them untouched", args)
	}
	args = []string{"--as-of", "2026-01-01T00:00:00Z", "mario"}
	if got := takeFlag(&args, "--as-of"); got != "2026-01-01T00:00:00Z" || len(args) != 1 || args[0] != "mario" {
		t.Errorf("takeFlag = %q leaving %v, want the value taken and mario left", got, args)
	}
}

// A blank positional is a missing one: `aura memory facts ""` or a quoted space must ask for the
// entity, not send the server an empty name.
func TestABlankPositionalIsMissing(t *testing.T) {
	t.Parallel()
	for _, argv := range [][]string{{"facts", ""}, {"facts", "   "}, {"search", "\t"}} {
		if _, err := memoryCallFor(argv, time.Now()); err == nil || !strings.Contains(err.Error(), "requires") {
			t.Errorf("%q mapped to a call (err=%v); want the missing argument named", argv, err)
		}
	}
}

// The memory tidy's baseline exports the whole memory through this verb, so it must reach the
// server's cap of 100 entities, not the tool's default of 50.
func TestMemoryEntitiesTakesALimit(t *testing.T) {
	t.Parallel()
	call, err := memoryCallFor([]string{"entities", "--limit", "100"}, time.Now())
	if err != nil {
		t.Fatalf("memoryCallFor: %v", err)
	}
	if got, _ := call.args["limit"].(int); got != 100 {
		t.Fatalf("limit = %v, want 100", call.args["limit"])
	}
	for _, bad := range []string{"0", "-3", "many"} {
		if _, err := memoryCallFor([]string{"entities", "--limit", bad}, time.Now()); err == nil {
			t.Errorf("--limit %q was accepted", bad)
		}
	}
}
