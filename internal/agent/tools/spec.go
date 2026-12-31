// Package tools defines the tool interface the agent loop dispatches against,
// the deferred-tool flag that keeps big specs out of the default LLM manifest,
// and the built-in `tool_search` hook the model uses to fetch deferred specs.
//
// Tool design rule: every tool with a long Description, examples, or a complex
// Parameters schema MUST set Deferred = true. The default LLM manifest then
// shows only Name + the first sentence of Description for those tools. The
// model loads the full spec on demand by calling `tool_search`, which protects
// the prompt cache (no per-turn manifest bloat) and lets the registry scale to
// N tools without context cost.
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/chetto1983/aura/internal/idempotency"
)

// ErrNoNonDeferredTool is returned by Registry.Validate when no actionable
// (non-deferred) capability tool is registered, excluding the always-on
// tool_search hook. It mirrors Anthropic's hard 400 ("At least one tool must be
// non-deferred"): a registry where every capability is deferred would let the
// model only search, never act.
var ErrNoNonDeferredTool = errors.New("registry: at least one non-deferred tool is required (excluding tool_search)")

// toolSearchName is the reserved name of the non-deferrable discovery hook; it is
// excluded from the Validate non-deferred count (it is never an actionable tool).
const toolSearchName = "tool_search"

// IsLoader reports whether name is tool_search, which loads tools and is never a capability: a
// scheduled task's consent never lists it, and a run may always call it.
func IsLoader(name string) bool { return name == toolSearchName }

// MetaActivatedTools is the ToolResult.Meta key tool_search sets to the list of tool names it loaded, so the runner can promote them into the callable set.
const MetaActivatedTools = "activated_tools"

// Spec is the LLM-visible metadata for a tool.
type Spec struct {
	Name string
	// Summary is one line describing the tool. It is NOT always on the wire, despite what
	// this field said until 2026-08-31: RenderToolDefs omits a deferred tool entirely, and
	// DeferredRoster lists it by NAME alone, so a deferred tool's Summary reaches the model
	// only once tool_search promotes it (which also brings the full Description). It IS used
	// for the Render() text manifest and as the wire Description fallback for a tool that
	// has none. Bare names in the roster match Claude Code, the agent this pattern is
	// modeled on (amendment #202).
	Summary     string
	Description string          // full description; only shown when not Deferred OR after a tool_search hit
	Parameters  json.RawMessage // JSON-schema for the tool arguments
	Deferred    bool            // true → full spec hidden until tool_search loads it
	// Mutating marks a tool that can change host state (write a file, run a
	// command, mutate the sandbox). Policy, operation admission and verification
	// consume this runtime-only hint; it is never wire-encoded. Conservative by
	// design: shell_exec is Mutating even though `ls` does not mutate, because the
	// agent cannot know statically whether a command writes.
	Mutating bool
	// Destructive marks a mutating operation whose effect is destructive or
	// externally irreversible and therefore must be withheld for operator policy.
	// It is runtime-only. The gateway saturates it upward to Mutating so a
	// contradictory descriptor cannot bypass the approval path.
	Destructive bool
	// Foreground marks a tool whose call must finish inside the turn that made it: the
	// agent loop never moves it to the background (BackgroundCalls). A tool with its own
	// way to outlive a turn sets it -- shell_exec promotes itself at its own cap,
	// video_generate detaches to its watcher, swarm_spawn delegates -- and so does
	// tool_poll. Runtime-only, never wire-encoded.
	Foreground bool
	// Multiplexed marks a tool that fronts several sub-actions behind one
	// `action`-style discriminator (skill/task/swarm_spawn). It is a descriptor
	// HINT for the policy gateway, NOT policy itself: the gateway's boot-guard uses
	// it to require that every Mutating multiplexed tool resolves to a concrete risk
	// tier, so a newly-added multiplexed action can never silently under-gate. Like
	// Mutating it is runtime-only and never wire-encoded (not LLM-visible).
	Multiplexed bool
	// TrustedRecipeSource is assigned only by the MCP bridge after classifying a
	// managed recipe. It is runtime metadata, never taken from a tool schema or
	// exposed to the model.
	TrustedRecipeSource string `json:"-"`
	// TrustedRecipeTool is the raw MCP tool name from the managed bridge. The
	// model-facing Spec.Name may be truncated and hash-suffixed at 64 bytes.
	TrustedRecipeTool string `json:"-"`
	// MCPServer is the namespace of the MCP server a bridged tool calls, set by the bridge
	// for every server. Its tools share one process and its state (an open document, the
	// active sheet), so the agent loop never runs two of them at once. Runtime-only.
	MCPServer string `json:"-"`
	// RecipientFields are the argument fields a Destructive MCP tool declares as naming the
	// people it sends to (_meta.recipient_fields, set by the bridge), which a scheduled run's
	// consent binds. Runtime-only.
	RecipientFields []string `json:"-"`
	// DeclaresMessage marks a Destructive MCP tool whose calls are messages that leave
	// (_meta.message_fields, set by the bridge). MessageFields are the arguments that are the
	// message's own text, in the order to show them; empty says it has none. A call with one of
	// the MessageUnless arguments true sends nothing and is no message. gateway.MessageFields
	// reads them for one call. Runtime-only.
	DeclaresMessage bool     `json:"-"`
	MessageFields   []string `json:"-"`
	MessageUnless   []string `json:"-"`
	// MessageKind is what the message is, as its server says (_meta.message_kind): "reply" or
	// "forward", say. "" when it does not. An approval card says it in words. Runtime-only.
	MessageKind string `json:"-"`
	// NamedBy pairs a Destructive MCP tool's id arguments with the arguments that name the same
	// thing in words (_meta.named_by, set by the bridge). Its server refuses a call whose name is
	// not that of the id, so an approval card shows the name alone. Runtime-only.
	NamedBy map[string]string `json:"-"`
	// Title is the human title an MCP server declares for the tool (Tool.Title, else
	// Annotations.Title), in the server's own language; "" for a tool that declares none,
	// built-ins included. An approval card's record keeps it. Runtime-only.
	Title string `json:"-"`
	// OperationScope, OperationNormalizer, and ReplayPolicy are Aura-owned
	// mutation metadata. They are runtime-only and never exposed to the model.
	OperationScope      idempotency.Scope
	OperationNormalizer string
	ReplayPolicy        ReplayPolicy
}

// ReplayPolicy is the finite way a completed mutation can be returned safely.
type ReplayPolicy string

// The replay policy, idempotency scopes, and argument normalizer a mutating tool
// declares in its Spec. ReplayToolResult is the only safe replay today: a repeated
// call returns the recorded ToolResult instead of re-running the mutation.
const (
	ReplayToolResult             ReplayPolicy      = "tool_result"
	OperationScopeAgent          idempotency.Scope = idempotency.ScopeAgentTool
	OperationScopeMCP            idempotency.Scope = idempotency.ScopeMCPTool
	OperationNormalizerCanonical                   = "canonical_tool_args_v1"
)

// OperationFingerprint hashes the typed tool name plus canonical JSON arguments.
// Parse errors are collapsed so model-controlled payload bytes never leak.
func OperationFingerprint(spec Spec, raw json.RawMessage) ([32]byte, error) {
	if !spec.Mutating || spec.OperationScope == "" || spec.OperationNormalizer == "" || spec.ReplayPolicy == "" {
		return [32]byte{}, errors.New("tool operation metadata is incomplete")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var normalized any
	if err := decoder.Decode(&normalized); err != nil {
		return [32]byte{}, errors.New("tool operation arguments are invalid")
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return [32]byte{}, errors.New("tool operation arguments are invalid")
	}
	fingerprint, err := idempotency.FingerprintTyped(struct {
		Tool string `json:"tool"`
		Args any    `json:"args"`
	}{Tool: spec.Name, Args: normalized})
	if err != nil {
		return [32]byte{}, errors.New("tool operation arguments are invalid")
	}
	return fingerprint, nil
}

// TrustLevel classifies whether a tool result came from host/operator-trusted
// logic or from attacker-controllable external bytes. The zero value means the
// result did not explicitly declare provenance.
type TrustLevel string

const (
	// TrustUntrusted marks a result as attacker-controllable external bytes, the
	// posture every tool that reaches the network or the filesystem must declare.
	TrustUntrusted TrustLevel = "untrusted"
	// TrustTrusted marks a result as host/operator-trusted, short-circuiting the
	// name-based untrusted-by-default fallback (AG-052). Used by the MCP bridge:
	// a mounted MCP server is operator-configured infrastructure, so its output is
	// trusted content like a built-in, not attacker bytes (aligns with Claude
	// Code's MCP posture). Size caps still bound it; only the distrust framing is
	// dropped.
	TrustTrusted TrustLevel = "trusted"
)

// ToolResultProvenance is runtime-only metadata consumed by the agent loop before
// a tool result is threaded back into the next LLM prompt. It is not rendered in
// the LLM-visible tool schema.
type ToolResultProvenance struct {
	Source string
	Trust  TrustLevel
}

// ToolResult is the value a tool's Execute returns. Preview is what the agent
// puts into the RoleTool history message (it is the full content for small
// outputs, or a truncated preview + a read_tool_output footer pointer for large
// ones). When an output exceeds the preview cap the full bytes are written to
// FullPath (the sidecar) and Truncated is true; Bytes is always the full
// (pre-truncation) length of the original content. See tools.NewResult (D-25).
type ToolResult struct {
	Preview    string // history-bound content: full content, or preview+footer when Truncated
	FullPath   string // sidecar path holding the full bytes; empty when not spilled
	Bytes      int    // full length of the original content in bytes
	Truncated  bool   // true when the output was spilled to a sidecar
	Meta       *ToolResultMeta
	Provenance *ToolResultProvenance
	// NotRun marks a refusal returned as a result rather than an error: the call did not run, so
	// no note may say it did (an accepted call's ran note, D23).
	NotRun bool
}

// Cancelled reports a call that may have acted without its answer (MetaCancelled).
func (r ToolResult) Cancelled() bool {
	return r.Meta != nil && (*r.Meta)[MetaCancelled] == true
}

// ToolResultMeta carries tool-specific structured fields for audit. It is behind
// a pointer so the zero ToolResult remains comparable in existing tests.
type ToolResultMeta map[string]any

// Tool is what the agent loop dispatches against. Execute returns a ToolResult
// (whose Preview is the content threaded back to the LLM) or an error.
// Implementations live in `internal/agent/tools/<name>.go`.
type Tool interface {
	Spec() Spec
	Execute(ctx context.Context, args json.RawMessage) (ToolResult, error)
}

// Registry holds the set of tools available to one agent.
//
// It is built at startup and then read on every turn, but it is no longer immutable: a
// remote MCP server that needs a human to authorize it cannot be mounted at process boot,
// because boot has no human and no identity. It is mounted when the authorization
// completes, which means tools arrive after the first read. LibreChat draws the same line —
// app-level connections at start-up, user-scoped connections created lazily
// (requiresUserScopedConnection, MCPManager.ts) — and a server behind OAuth is always the
// second kind.
//
// The mutex is therefore load-bearing rather than defensive: without it, mounting a newly
// authorized server races every in-flight turn's manifest render.
type Registry struct {
	mu    sync.RWMutex
	tools map[string]Tool
}

// NewRegistry returns an empty Registry ready for boot-time Register calls.
func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]Tool)}
}

// Register adds a tool to the registry, keyed by its Spec().Name. Registration
// is a boot-time operation (the registry is immutable for the lifetime of a run),
// so a duplicate name is a programming error — two tools fighting for one name,
// where a silent overwrite would shadow the first tool and leave the model
// dispatching against whichever happened to register last. It therefore FAILS
// LOUD with a panic at registration time, the same way net/http panics on a
// duplicate route. Register has no error return because no caller can sensibly
// recover from a static wiring collision: fix the wiring.
func (r *Registry) Register(t Tool) {
	name := t.Spec().Name
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.tools[name]; dup {
		panic(fmt.Sprintf("tools.Registry.Register: duplicate tool name %q — a tool with this name is already registered", name))
	}
	r.tools[name] = t
}

// Adopt registers a set of tools that may already be present, replacing any it collides
// with. Production never replaces a tool in place: a remount Forgets the server's prefix
// and Registers again (mcptools bridge.go), so Register can keep failing loud on a
// collision. Adopt is the seam for tests in other packages that swap a mounted tool for a
// wrapped copy of itself.
func (r *Registry) Adopt(tools []Tool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range tools {
		r.tools[t.Spec().Name] = t
	}
}

// Forget removes every tool whose name begins with prefix, returning how many went. It is
// the unmount half: a server the operator disabled or removed must stop being offered to
// the model without waiting for a restart.
func (r *Registry) Forget(prefix string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for name := range r.tools {
		if strings.HasPrefix(name, prefix) {
			delete(r.tools, name)
			n++
		}
	}
	return n
}

// HasPrefix reports whether any registered tool name begins with prefix. It answers "is
// this server mounted?" for the governance board, which namespaces every mount as
// <server>__<tool>.
func (r *Registry) HasPrefix(prefix string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for name := range r.tools {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// Get returns the tool registered under name, reporting whether it exists.
func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	return t, ok
}

// All returns the registered tools in map-iteration order. Callers that render a
// manifest must sort the result — the order is deliberately not stable here.
func (r *Registry) All() []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Tool, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, t)
	}
	return out
}

// ByTrustedRecipe returns the tool the MCP bridge mounted from a managed recipe's tool, by
// that classification and never by its registered name, which the bridge may truncate and
// hash. Two mounts of one recipe resolve to the lowest name, so the choice does not follow
// map order.
func (r *Registry) ByTrustedRecipe(recipe, tool string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var found Tool
	for name, t := range r.tools {
		spec := t.Spec()
		if spec.TrustedRecipeSource != recipe || spec.TrustedRecipeTool != tool {
			continue
		}
		if found == nil || name < found.Spec().Name {
			found = t
		}
	}
	return found, found != nil
}

// Validate fails closed when no actionable (non-deferred) capability tool is
// registered, mirroring Anthropic's hard 400. tool_search is excluded from the
// count because it is a non-deferrable discovery hook, never an actionable tool —
// dropping that exclusion would let a search-only registry pass (RESEARCH Pitfall
// 5). Call it once at boot after all Register calls (the registry is empty at
// construction, so a constructor-time check is impossible).
func (r *Registry) Validate() error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, t := range r.tools {
		s := t.Spec()
		if !s.Deferred && s.Name != toolSearchName {
			return nil
		}
	}
	return ErrNoNonDeferredTool
}
