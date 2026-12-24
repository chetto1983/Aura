package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// probe.go is the structured, per-server live MCP probe (GOV-01). It is extracted
// from the cmd/aura `mcp doctor` text-writer (writeRuntimeCheck/writeRecipeChecks) so
// the governance board handler can fan a bounded probe per row and render structured
// results instead of parsing CLI text. The CLI doctor now renders from these results.
//
// Concurrency / isolation (28-RESEARCH Hard Problem 3): ProbeServer takes the
// caller-supplied context so the handler can bound EACH server with
// context.WithTimeout(r.Context(), 3*time.Second). A hung or dead server fails ONLY
// its own ProbeResult (OK=false, Err set) — it never panics and never blocks past the
// supplied deadline, because the dial + tools/list run under that context and the
// client is always closed. The probe targets ONLY the ManagedServer value the caller
// looked up in the loaded config (prohibition #5: configured-servers-only, never a
// URL/command supplied by a request body).

// ProbeResult is the structured outcome of probing one configured MCP server. Detail
// is a human-readable status line (already secret-redacted); Err is the failure when
// OK is false (also redacted). ToolCount is the live tools/list count on success.
type ProbeResult struct {
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	ToolCount int    `json:"tool_count"`
	Detail    string `json:"detail"`
	Err       string `json:"err,omitempty"`
	// AuthRequired: the server answered by asking for an authorization, or refused the key. Typed, so that nobody
	// reads it out of Err.
	AuthRequired bool `json:"-"`
}

// ProbeServerWithOptions dials one configured MCP server under ctx, completes the initialize
// handshake, and counts its advertised tools (tools/list) — the real "mounted tool
// count", not a mere LookPath reachability check (the heavier live probe GOV-01's
// acceptance requires). It probes BOTH transports: a streamable-HTTP server is dialed
// over its endpoint (OpenServer → OpenHTTP, deriving auth from env) exactly like the
// agent's own mount, and a stdio server is spawned. Previously HTTP servers were reported
// "reachable-by-config" with ToolCount=0, which made the cockpit governance board show
// 0 tools for every HTTP recipe (memory, calendar, pim, whatsapp) even when the agent had
// mounted their full tool surface — a false "broken" signal. A dial, handshake, or list
// failure yields OK=false with a redacted Err for THAT server only (bounded by ctx).
//
// It is exported so cmd/aura's `mcp doctor` (package main) can render its text output
// from the same structured probe the governance handler consumes. egress is the
// composition root's policy, keeping diagnostics on the identical network boundary as
// agent mounts.
//
// opts carries the caller's credentials: a board that probes without them reports
// "dial failed" for every server behind OAuth, which is a lie about a server whose tools
// are mounted and working.
//
// A probe only looks: it starts no consent and registers no client.
func ProbeServerWithOptions(ctx context.Context, name string, server ManagedServer, egress EgressPolicy, opts SessionOptions) ProbeResult {
	res := ProbeResult{Name: name}

	// A stdio server with no launch command cannot be dialed; an HTTP server is keyed by
	// its URL, so this guard applies only to the stdio transport.
	if normalizedServerType(server) != ServerTypeStreamableHTTP && strings.TrimSpace(server.Command) == "" {
		res.Detail = "runtime missing command"
		res.Err = res.Detail
		return res
	}

	opts.OAuth.LookOnly = true
	session, err := OpenSDKSession(ctx, name, server, egress, opts)
	if errors.Is(err, ErrNoBox) {
		res.Detail = "runs in each identity's sandbox box; not probed from here"
		res.Err = res.Detail
		return res
	}
	if err != nil {
		res.AuthRequired = wantsCredential(err)
		res.Detail = "dial failed"
		res.Err = RedactSecrets(err.Error())
		return res
	}
	defer func() { _ = session.Close() }()

	count, err := countTools(ctx, server, session)
	if err != nil {
		res.AuthRequired = wantsCredential(err)
		res.Detail = "tools/list failed"
		res.Err = RedactSecrets(err.Error())
		return res
	}
	res.OK = true
	res.ToolCount = count
	res.Detail = RedactSecrets(fmt.Sprintf("ok (%d tools)", count))
	return res
}

// wantsCredential tells a server that wants a consent, or refused the credential it was given,
// from one that failed.
func wantsCredential(err error) bool {
	return errors.Is(err, ErrOAuthAuthorizationRequired) || errors.Is(err, ErrStaticBearerRejected)
}

// countTools drains the SDK's paginated tools iterator. Not ListTools: that returns one
// page, and a server with more tools than a page holds would be reported at its first
// page's length — a wrong number that looks like a right one. Cursor handling is
// capability the hand-rolled client never had, and it is the reason this probe is
// strictly better than the one it replaces, not merely equivalent.
func countTools(ctx context.Context, server ManagedServer, session *sdkmcp.ClientSession) (count int, err error) {
	boundary := sdkStdioListBoundary
	if normalizedServerType(server) == ServerTypeStreamableHTTP {
		boundary = sdkHTTPListBoundary
	}
	ctx, end := boundary.Start(ctx)
	defer end.PanicSafe(&err)

	for _, iterErr := range session.Tools(ctx, nil) {
		if iterErr != nil {
			return 0, iterErr
		}
		count++
	}
	return count, nil
}
