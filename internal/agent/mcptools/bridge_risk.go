package mcptools

import (
	"log/slog"
	"maps"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// mcpActionClass is the risk tier a trusted-recipe MCP source's table assigns to
// one of its tools.
type mcpActionClass uint8

// The four mcpActionClass values, in ascending risk order: mcpActionUnknown is
// the zero value a tool absent from the table reads as, mcpActionRead never
// gates, mcpActionMutate gates as an ordinary reversible write, and
// mcpActionDestructive gates as an externally irreversible action.
const (
	mcpActionUnknown mcpActionClass = iota
	mcpActionRead
	mcpActionMutate
	mcpActionDestructive
)

const whatsAppRecipeSource = "recipe:whatsapp"

// trustedRecipeActions tiers each trusted recipe's tools by their raw MCP tool
// name, the one lookup classifyToolRisk does.
var trustedRecipeActions = map[string]map[string]mcpActionClass{
	mcpmanager.BrowserRecipeSource: browserRecipeActions,
	whatsAppRecipeSource: {
		"list_chats":                 mcpActionRead,
		"list_messages":              mcpActionRead,
		"search_contacts":            mcpActionRead,
		"get_contact":                mcpActionRead,
		"get_chat":                   mcpActionRead,
		"get_contact_chats":          mcpActionRead,
		"get_direct_chat_by_contact": mcpActionRead,
		"get_last_interaction":       mcpActionRead,
		"get_message_context":        mcpActionRead,
		// Read, and deliberately so, even though it warms the bridge's media cache on
		// the way: it sends nothing, alters no remote state, and returns bytes the
		// caller can already read the message for. That classification is what lets a
		// rendered view fetch a photo at all (CallForView admits read-only tools only),
		// which is the whole reason the tool exists — download_media next to it hands
		// back a container path no browser can open, so a view could only ever show a
		// placeholder where the picture belongs. The incidental write is a cache, not
		// an effect the user would want approval over.
		"get_media_data":     mcpActionRead,
		"download_media":     mcpActionMutate,
		"send_audio_message": mcpActionDestructive,
		"send_file":          mcpActionDestructive,
		"send_message":       mcpActionDestructive,
		"send_reaction":      mcpActionDestructive,
	},
	// The tools cmd/arcadedb-mcp actually serves. The names here were the
	// PREVIOUS memory server's — memory_add_fact, memory_add_entity, memory_update,
	// memory_add_preference, memory_create_relationship, memory_get_entity — and
	// none of them exists any more. A tool absent from this table falls through to
	// the unannotated default in mcpToolRisk, which is `return true, true`: so
	// every write to her own memory was classified Destructive and stopped the turn
	// to ask the operator whether Aura may remember something. Seen live in the
	// cockpit on 2026-08-03 on memory_upsert_fact.
	//
	// Memory writes execute in the requesting turn: the gateway must not turn an explicit
	// memory operation into a second confirmation loop. That covers memory_forget and a batch
	// that forgets too: memory is not destructive (operator, 2026-12-11 and 2026-12-12; prd.md
	// §5). The table is authoritative, so the DestructiveHint the server declares for other
	// clients raises none of them.
	mcp.SourceRecipeMemory: {
		"graph_schema":          mcpActionRead,
		"graph_diagnostics":     mcpActionRead,
		"graph_path":            mcpActionRead,
		"memory_recall":         mcpActionRead,
		"memory_search":         mcpActionRead,
		"memory_entities":       mcpActionRead,
		"memory_facts_about":    mcpActionRead,
		"memory_digest":         mcpActionRead,
		"memory_upsert_fact":    mcpActionMutate,
		"memory_batch":          mcpActionMutate,
		"memory_merge_entities": mcpActionMutate,
		"memory_reembed":        mcpActionMutate,
		"memory_forget":         mcpActionMutate,
	},
}

// authoritativeRecipeActions are the tables that are their source's whole policy: a server's hints neither
// raise nor lower a tool they name, and a tool they do not name fails closed (tableToolRisk). Craft's,
// whose servers call even their reads destructive, and the CRM's, whose server calls its updates so.
var authoritativeRecipeActions = func() map[string]map[string]mcpActionClass {
	tables := maps.Clone(craftRecipeActions)
	tables[mcp.SourceRecipeCRM] = crmRecipeActions
	tables[mcp.SourceRecipeMemory] = trustedRecipeActions[mcp.SourceRecipeMemory]
	return tables
}()

func managedBridgePolicy(server mcp.ManagedServer) bridgePolicy {
	policy := bridgePolicy{memorySurface: mcp.IsSharedAdminGoverned(server)}
	serverType, trust, err := mcp.Classify(server)
	if err != nil {
		return policy
	}
	settings, oauthErr := mcp.OAuthSettingsFromEnv(server.Env)
	oauthScoped := serverType == mcp.ServerTypeStreamableHTTP && oauthErr == nil && mcp.UsesOAuth(server, settings)
	policy.identityScoped = oauthScoped || mcp.IsBoxRuntime(server)
	// Rendering a server's own document is a larger grant than calling its tools,
	// so it is gated on the trust class and on nothing else (mcp.TrustMayRenderViews).
	policy.views = mcp.TrustMayRenderViews(trust)
	if trust != mcp.TrustTrustedRecipe {
		return policy
	}
	source := strings.TrimSpace(server.Source)
	policy.recipe = source
	_, trusted := trustedRecipeActions[source]
	_, authoritative := authoritativeRecipeActions[source]
	if trusted || authoritative {
		policy.recipeSource = source
	}
	return policy
}

// mcpToolRisk classifies risk from the SDK's own *sdkmcp.Tool. t.Annotations is a
// POINTER (unlike the deleted mcp.ToolDef.Annotations, which was a value) and may
// be nil — a nil Annotations must take the same branch an unannotated ToolDef
// took: the fail-closed `return true, true` default, asserted below.
func mcpToolRisk(policy bridgePolicy, t *sdkmcp.Tool) (mutating, destructive bool) {
	mutating, destructive = classifyToolRisk(policy, t)
	logToolAnnotations(t.Name, t.Annotations, mutating, destructive)
	return mutating, destructive
}

// classifyToolRisk is the decision itself, kept separate from the logging so every
// branch can return directly and the log record is emitted exactly once.
func classifyToolRisk(policy bridgePolicy, t *sdkmcp.Tool) (mutating, destructive bool) {
	if actions, ok := authoritativeRecipeActions[policy.recipeSource]; ok {
		return tableToolRisk(actions, t.Name)
	}
	if actions := trustedRecipeActions[policy.recipeSource]; actions != nil {
		if action, ok := actions[t.Name]; ok {
			if explicitDestructive(t.Annotations) {
				return true, true
			}
			switch action {
			case mcpActionRead:
				return false, false
			case mcpActionMutate:
				return true, false
			case mcpActionDestructive:
				return true, true
			}
		}
	}
	// a is captured once so every read below goes through this single pointer —
	// no scattered `t.Annotations.X` dot chains that would panic on a nil pointer
	// if the guard above ever moved.
	a := t.Annotations
	if a == nil {
		return true, true
	}
	if a.ReadOnlyHint && !explicitDestructive(a) {
		// Reading an open world is still reading: the two new hints cannot move a
		// declared read-only tool, and must not be allowed to.
		return false, false
	}
	if a.DestructiveHint == nil {
		return true, true
	}
	// The one escalation D-107 adds. It sits AFTER the read-only and nil-destructive
	// cases so it can only ever raise a tier, never lower one, and only in the
	// fallback branch — a recipe-listed tool never reaches here.
	if unsafeToRepeatBeyondAura(a) {
		return true, true
	}
	return true, *a.DestructiveHint
}

// logToolAnnotations makes the adoption visible in a boot log, so an operator can see
// the two-hint truncation is gone without reading code.
func logToolAnnotations(name string, a *sdkmcp.ToolAnnotations, mutating, destructive bool) {
	slog.Debug("mcp tool annotations",
		"tool", name,
		"read_only", a != nil && a.ReadOnlyHint,
		"destructive", explicitDestructive(a),
		"idempotent", annotationIdempotent(a),
		"open_world", annotationOpenWorld(a),
		"mutating", mutating,
		"tier_destructive", destructive,
	)
}

func explicitDestructive(annotations *sdkmcp.ToolAnnotations) bool {
	return annotations != nil && annotations.DestructiveHint != nil && *annotations.DestructiveHint
}

// annotationIdempotent reads IdempotentHint, whose documented default is FALSE
// (go-sdk@v1.7.0 mcp/protocol.go, ToolAnnotations struct, field IdempotentHint:
// "Default: false"). It is a plain bool, so the zero value already is the default;
// the reader exists so every hint is read through one named place.
func annotationIdempotent(a *sdkmcp.ToolAnnotations) bool {
	return a != nil && a.IdempotentHint
}

// annotationOpenWorld reads OpenWorldHint, whose documented default is TRUE
// (go-sdk@v1.7.0 mcp/protocol.go, ToolAnnotations struct, field OpenWorldHint:
// "Default: true").
//
// The default is counter-intuitive and is the whole reason this reader exists: an
// ABSENT pointer means the MORE dangerous reading, not the safer one. Taking Go's
// zero value here would silently treat every unannotated tool as closed-world.
func annotationOpenWorld(a *sdkmcp.ToolAnnotations) bool {
	if a == nil || a.OpenWorldHint == nil {
		return true
	}
	return *a.OpenWorldHint
}

// This predicate names the condition the new escalation turns on: a tool that
// writes (not read-only), whose repetition is not declared harmless (not
// idempotent), and whose effect lands outside anything Aura can undo (open world).
//
// Non-idempotent means a redial-and-reissue can never be proven safe; open-world means
// the effect is beyond Aura's reach once it has happened. Together they describe a call
// that deserves the operator's eyes even though the server declined to call it
// destructive.
func unsafeToRepeatBeyondAura(a *sdkmcp.ToolAnnotations) bool {
	return a != nil && !a.ReadOnlyHint && !annotationIdempotent(a) && annotationOpenWorld(a)
}
