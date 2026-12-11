package mcptools

import (
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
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

const (
	calendarRecipeSource = "recipe:calendar"
	whatsAppRecipeSource = "recipe:whatsapp"
)

// trustedRecipeActions tiers each trusted recipe's tools by their raw MCP tool
// name, the one lookup classifyToolRisk does. The calendar keys are the PIM
// fork's 29 tool names, which equal upstream's (2026-11-23 split: the fork no
// longer multiplexes them behind one tool with an action argument).
var trustedRecipeActions = map[string]map[string]mcpActionClass{
	mcpmanager.BrowserRecipeSource: browserRecipeActions,
	calendarRecipeSource: {
		"list_accounts":              mcpActionRead,
		"get_emails":                 mcpActionRead,
		"get_email_details":          mcpActionRead,
		"search_emails":              mcpActionRead,
		"list_calendars":             mcpActionRead,
		"get_calendar_events":        mcpActionRead,
		"get_calendar_event_details": mcpActionRead,
		"get_contacts":               mcpActionRead,
		"search_contacts":            mcpActionRead,
		"get_contact_details":        mcpActionRead,
		"create_event":               mcpActionMutate,
		"update_event":               mcpActionMutate,
		"mark_email_read":            mcpActionMutate,
		"respond_to_event":           mcpActionDestructive,
		"send_email":                 mcpActionDestructive,
		"delete_email":               mcpActionDestructive,
		// move_email is Destructive even though a move is nominally reversible,
		// because 'trash' is one of its accepted destinations: tiering it Mutate
		// would let move_email(destination:"trash") reach the same outcome as
		// delete_email while bypassing delete_email's approval gate, making that
		// gate decorative. Same reasoning as escalate-only — the tier follows the
		// worst reachable outcome, not the usual one.
		"move_email": mcpActionDestructive,

		// The twelve the fork's first curation round left unreachable. Upstream
		// serves 29 tools; the curated enum published 17, and the difference was
		// not cosmetic -- delete_event was missing while create_event and
		// update_event were present, so an agent could create an event and never
		// remove it. Tiered here on the same escalate-only rule as their siblings.
		"get_guide":                    mcpActionRead,
		"get_unsubscribe_info":         mcpActionRead,
		"get_email_attachment":         mcpActionRead,
		"get_contextual_email_summary": mcpActionRead,
		"create_contact":               mcpActionMutate,
		"update_contact":               mcpActionMutate,
		// bulk_mark_emails_read hides every unread mail at once, from the operator and from the
		// next briefing; which mails were unread does not come back (2026-10-31 audit, A3). The
		// single mark_email_read stays an ordinary write.
		"bulk_mark_emails_read": mcpActionDestructive,
		"delete_event":          mcpActionDestructive,
		"delete_contact":        mcpActionDestructive,
		"bulk_delete_emails":    mcpActionDestructive,
		// bulk_move_emails inherits move_email's reasoning exactly: 'trash' is an
		// accepted destination, so tiering it Mutate would route around
		// bulk_delete_emails' gate. unsubscribe_from_email is Destructive because it
		// makes an outward request to a third party on the operator's behalf, and no
		// second call takes it back.
		"bulk_move_emails":       mcpActionDestructive,
		"unsubscribe_from_email": mcpActionDestructive,
	},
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
	// memory operation into a second confirmation loop. memory_forget is the exception,
	// because it destroys what a supersede would keep: Destructive, so an interactive turn
	// asks once and a run with no operator is denied unless the identity holds an "always" for it
	// (prd.md §5, 2026-10-30 and 2026-11-29). Its dry run
	// only counts and stays a read (MemoryForgetDryRun). The table is authoritative since
	// 2026-12-11 (operator: memory is not destructive): the server's DestructiveHint on
	// memory_batch and memory_merge_entities no longer raises them, and a batch that forgets
	// is graded by its arguments (MemoryBatchForgets).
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
		"memory_forget":         mcpActionDestructive,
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

// MemoryForgetDryRun reports whether a call is the memory recipe's memory_forget asked only to
// count. The server answers a dry run before any write (internal/arcadedb/forget.go), so the
// gateway classifies it as a read. The recipe fields are assigned only by this bridge, never by a
// server or the model.
//
// The key is read exactly, the last occurrence winning, because that is what reaches the server:
// the bridge re-encodes the arguments from a map (bridge_call.go), and go-sdk v1.8.0 decodes them
// case-sensitively (its internal/json sets DontMatchCaseInsensitiveStructFields). Decoding into a
// struct with encoding/json would also take "DRY_RUN", which the server ignores.
func MemoryForgetDryRun(spec tools.Spec, rawArgs json.RawMessage) bool {
	if spec.TrustedRecipeSource != mcp.SourceRecipeMemory || spec.TrustedRecipeTool != "memory_forget" {
		return false
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(rawArgs, &args) != nil {
		return false
	}
	var dryRun bool
	return json.Unmarshal(args["dry_run"], &dryRun) == nil && dryRun
}

// MemoryBatchForgets reports whether a call is the memory recipe's memory_batch carrying a forget
// operation, the one part of a batch that destroys. Arguments it cannot read are graded as
// forgetting: fail closed. Keys are read exactly, the last occurrence winning, as for
// MemoryForgetDryRun.
func MemoryBatchForgets(spec tools.Spec, rawArgs json.RawMessage) bool {
	if spec.TrustedRecipeSource != mcp.SourceRecipeMemory || spec.TrustedRecipeTool != "memory_batch" {
		return false
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(rawArgs, &args) != nil {
		return true
	}
	var operations []map[string]json.RawMessage
	if json.Unmarshal(args["operations"], &operations) != nil {
		return true
	}
	for _, operation := range operations {
		var kind string
		if json.Unmarshal(operation["type"], &kind) != nil || kind == "forget" {
			return true
		}
	}
	return false
}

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
	policy.neverLoaded = source == calendarRecipeSource
	return policy
}

// CalendarToolNames lists the PIM's raw tool names, sorted: the keys of its risk table.
func CalendarToolNames() []string {
	return slices.Sorted(maps.Keys(trustedRecipeActions[calendarRecipeSource]))
}

// warnCalendarToolDrift WARNs by name, in both directions, when the tools a PIM mount
// advertises and the risk table disagree. The names live in another repository and can
// drift without Aura noticing. A WARN and not a boot failure, because MCP mounts are
// fail-soft and a rename there is an outage, not a wiring bug; an unknown tool still
// classifies Destructive (classifyToolRisk), so this is the loud half of that pair.
func warnCalendarToolDrift(namespace string, advertised []*sdkmcp.Tool) {
	table := trustedRecipeActions[calendarRecipeSource]
	served := make(map[string]struct{}, len(advertised))
	for _, t := range advertised {
		served[t.Name] = struct{}{}
		if _, ok := table[t.Name]; !ok {
			slog.Warn("mcp calendar tool has no risk-table entry", "namespace", namespace, "tool", t.Name)
		}
	}
	for _, name := range CalendarToolNames() {
		if _, ok := served[name]; !ok {
			slog.Warn("mcp risk table has a calendar tool the server no longer advertises", "namespace", namespace, "tool", name)
		}
	}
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
	// A PIM tool the table does not name is one nobody tiered. It reaches mail, calendars
	// and contacts, so the fork's own hints must not lower it (spec 2026-11-23 §5.1).
	if policy.recipeSource == calendarRecipeSource {
		return true, true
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
