package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/chetto1983/aura/internal/toolinvocations"
	"github.com/chetto1983/aura/internal/utf8cut"
	"github.com/google/uuid"
)

const (
	reasoningGraphSummaryRunes     = 4096
	reasoningGraphObservationRunes = 1024
	reasoningGraphReferenceRunes   = 256
	reasoningGraphMaxSteps         = 64
	reasoningGraphMaxToolsPerStep  = 32
	reasoningGraphMaxReferences    = 32
	reasoningGraphMaxArgumentDepth = 8
)

// ReasoningGraphSink is the narrow identity-scoped graph persistence boundary. The runner
// offers each trace at turn completion, after the answer is committed, so a production sink
// must not write inline: ReasoningTraceWriter queues it.
type ReasoningGraphSink interface {
	UpsertReasoningTrace(context.Context, arcadedb.ReasoningTrace) error
}

// ReasoningDeletionStore removes derived traces before their authoritative source disappears.
type ReasoningDeletionStore interface {
	DeleteReasoningBySource(context.Context, arcadedb.ReasoningDeleteSelector) (int, error)
}

// ReasoningTraceBuilder accumulates one turn's trace: the reasoning of its accepted attempt and
// every tool call the turn ran, across discarded rounds.
type ReasoningTraceBuilder struct {
	runID     uuid.UUID
	summary   strings.Builder
	runes     int
	createdAt time.Time
	steps     []reasoningStepBuilder
	afterTool bool
	seenCalls map[string]struct{}
}

type reasoningStepBuilder struct {
	summary   strings.Builder
	createdAt time.Time
	tools     []arcadedb.ReasoningToolCall
}

type reasoningToolPolicy struct {
	observation     bool
	artifact        bool
	entityArgFields []string
}

// reasoningToolPolicies declares the EXTRA disclosures a named tool authorizes.
// Absence from it is no longer a refusal to record: every tool call earns a
// vertex carrying its name, status, duration and argument DIGEST, and a call
// that did NOT succeed also carries its result preview -- which is the error the
// next turn has to learn from. Operator directive 2026-09-03 ("you can store
// every think so agent can learn from past error"), consistent with the
// single-trusted-operator posture of PRD amendment #50.
//
// It replaces a six-name allowlist that left the audit describing what Aura
// thought and almost nothing of what it did: measured the same day on the live
// graph, 95 reasoning steps had produced 7 ReasoningToolCall vertices, six of
// them send_file. A successful call's OUTPUT still stays out unless its tool
// opts in -- a success teaches little and every result preview would balloon the
// graph -- so the map below is now about what to add, not about who gets in.
//
// entityArgFields names the argument LEAF fields that carry an entity name. The
// extractor walks the whole argument tree for them, because the tool that
// actually writes memory is memory_batch, whose subjects and objects live under
// operations[].fact. memory_batch was already listed here but declared NO entity
// fields, so the one tool that creates entities contributed none: measured
// 2026-09-03 on the live graph, 89 traces and 0 TOUCHED edges.
var reasoningToolPolicies = map[string]reasoningToolPolicy{
	"memory_batch":       {entityArgFields: []string{"subject", "object", "entity", "source", "target"}},
	"memory_forget":      {entityArgFields: []string{"entity"}},
	"memory_recall":      {},
	"memory_upsert_fact": {entityArgFields: []string{"subject", "object"}},
	"send_file":          {observation: true, artifact: true},
	"task":               {},
}

// MCP-served tools reach the runner namespaced ("memory__memory_upsert_fact")
// while native tools do not, so a bare-name-only map silently drops every memory
// tool from the reasoning graph and no TOUCHED edge is ever written. Resolve the
// bare suffix after the namespace delimiter too, mirroring cmd/aura's resolver.
func lookupReasoningToolPolicy(name string) reasoningToolPolicy {
	if policy, ok := reasoningToolPolicies[name]; ok {
		return policy
	}
	if _, bare, namespaced := strings.Cut(name, "__"); namespaced {
		return reasoningToolPolicies[bare]
	}
	return reasoningToolPolicy{}
}

// DiscardReasoning repudiates the reasoning streamed so far and keeps the tools. A discard
// withdraws only the current round's prose and fires before that round runs a tool, so every
// call seen so far belongs to an earlier, accepted round: it ran, and conversation_turns and
// the tool ledger keep it. A step left with no tool is dropped; the next reasoning event
// opens a new step, as it does after any tool.
func (b *ReasoningTraceBuilder) DiscardReasoning() {
	kept := b.steps[:0]
	for i := range b.steps {
		if len(b.steps[i].tools) == 0 {
			continue
		}
		b.steps[i].summary.Reset()
		kept = append(kept, b.steps[i])
	}
	if len(kept) == 0 {
		b.Reset()
		return
	}
	b.steps = kept
	b.summary.Reset()
	b.runes = 0
	b.afterTool = true
}

// Reset empties the builder, as after a commit.
func (b *ReasoningTraceBuilder) Reset() {
	b.runID = uuid.Nil
	b.summary.Reset()
	b.runes = 0
	b.createdAt = time.Time{}
	b.steps = nil
	b.afterTool = false
	b.seenCalls = nil
}

// start opens the trace on an attempt's first observed event, reasoning or tool, so a turn
// that exposed no reasoning still records what it ran.
func (b *ReasoningTraceBuilder) start(ev *agent.Event) {
	if b.runID != uuid.Nil {
		return
	}
	b.runID = ev.RequestID
	b.createdAt = ev.Timestamp.UTC()
	if b.createdAt.IsZero() {
		b.createdAt = time.Now().UTC()
	}
}

// ObserveReasoning accepts only the provider-visible reasoning event shape that
// the runner's authorization gate has already approved.
func (b *ReasoningTraceBuilder) ObserveReasoning(ev *agent.Event) {
	if ev == nil || ev.RequestID == uuid.Nil || ev.LLMResponse == nil || ev.LLMResponse.Reasoning == "" {
		return
	}
	if b.runID != uuid.Nil && b.runID != ev.RequestID {
		return
	}
	b.start(ev)
	kept := b.appendReasoning(ev.LLMResponse.Reasoning)
	if kept == "" {
		return
	}
	if len(b.steps) == 0 || b.afterTool {
		if len(b.steps) == reasoningGraphMaxSteps {
			return
		}
		createdAt := ev.Timestamp.UTC()
		if createdAt.IsZero() {
			createdAt = b.createdAt
		}
		b.steps = append(b.steps, reasoningStepBuilder{createdAt: createdAt})
		b.afterTool = false
	}
	step := &b.steps[len(b.steps)-1]
	step.summary.WriteString(kept)
}

// ObserveToolInvocation joins one structured runtime tool event to the active trace. The
// attempt's first valid tool event opens the trace when no reasoning did: measured
// 2026-10-06, the graph reached 9 of the lab VM's 16 tool turns, because a turn with no
// exposed reasoning had nothing to open it. Once open, another attempt's events are foreign.
func (b *ReasoningTraceBuilder) ObserveToolInvocation(ev *agent.Event) {
	if ev == nil || ev.RequestID == uuid.Nil || ev.Actions.ToolInvocation == nil ||
		ev.Actions.ToolInvocation.Event != agent.ToolInvocationEnd {
		return
	}
	if b.runID != uuid.Nil && ev.RequestID != b.runID {
		return
	}
	ti := ev.Actions.ToolInvocation
	policy := lookupReasoningToolPolicy(ti.ToolName)
	status, ok := reasoningToolStatus(ti.Status)
	if !ok || strings.TrimSpace(ti.ToolName) == "" || strings.TrimSpace(ti.ToolCallID) == "" {
		return
	}
	if _, duplicate := b.seenCalls[ti.ToolCallID]; duplicate {
		return
	}
	b.start(ev)
	// A turn that never exposes reasoning keeps every call in one step, so a full step
	// spills into a new one rather than losing calls the step budget still has room for.
	if len(b.steps) == 0 || (len(b.steps[len(b.steps)-1].tools) == reasoningGraphMaxToolsPerStep &&
		len(b.steps) < reasoningGraphMaxSteps) {
		createdAt := ev.Timestamp.UTC()
		if createdAt.IsZero() {
			createdAt = b.createdAt
		}
		b.steps = append(b.steps, reasoningStepBuilder{createdAt: createdAt})
	}
	step := &b.steps[len(b.steps)-1]
	if len(step.tools) == reasoningGraphMaxToolsPerStep {
		return
	}
	tool := arcadedb.ReasoningToolCall{
		CallID: strings.TrimSpace(ti.ToolCallID), ToolName: ti.ToolName,
		Status: status, DurationMillis: max(ti.DurationMS, 0),
		ArgumentDigest: reasoningArgumentDigest(ti.Arguments),
	}
	// A failure is recorded for every tool, opted in or not: "it failed" without
	// the reason is the one fact that cannot be acted on.
	if policy.observation || status != "succeeded" {
		tool.Observation = reasoningObservation(ti.ResultPreview)
	}
	if policy.artifact && status == "succeeded" {
		tool.ArtifactRefs = reasoningArtifactRefs(ti.Meta)
	}
	if status == "succeeded" {
		tool.EntityRefs = reasoningEntityRefs(ti.Arguments, policy.entityArgFields)
	}
	step.tools = append(step.tools, tool)
	if b.seenCalls == nil {
		b.seenCalls = make(map[string]struct{})
	}
	b.seenCalls[ti.ToolCallID] = struct{}{}
	b.afterTool = true
}

func (b *ReasoningTraceBuilder) appendReasoning(delta string) string {
	remaining := reasoningGraphSummaryRunes - b.runes
	if remaining <= 0 {
		return ""
	}
	count := utf8.RuneCountInString(delta)
	if count <= remaining {
		b.summary.WriteString(delta)
		b.runes += count
		return delta
	}
	kept := utf8cut.RunePrefix(delta, remaining)
	b.summary.WriteString(kept)
	b.runes += remaining
	return kept
}

// CommitSourceTurn finalizes one successful trace against an already-committed
// authoritative assistant turn. A step needs reasoning or a tool call; a trace needs one
// such step.
func (b *ReasoningTraceBuilder) CommitSourceTurn(
	identityID, conversationID string,
	turnSeq int,
	terminalAt time.Time,
) (arcadedb.ReasoningTrace, bool) {
	summary := strings.TrimSpace(b.summary.String())
	if b.runID == uuid.Nil || strings.TrimSpace(identityID) == "" ||
		strings.TrimSpace(conversationID) == "" || turnSeq <= 0 {
		return arcadedb.ReasoningTrace{}, false
	}
	if terminalAt.IsZero() {
		terminalAt = time.Now().UTC()
	}
	steps := make([]arcadedb.ReasoningStep, 0, len(b.steps))
	sourceRef := reasoningSourceRef(conversationID, turnSeq)
	for _, pending := range b.steps {
		stepSummary := strings.TrimSpace(pending.summary.String())
		if stepSummary == "" && len(pending.tools) == 0 {
			continue
		}
		tools := append([]arcadedb.ReasoningToolCall(nil), pending.tools...)
		for index := range tools {
			tools[index].SourceRef = sourceRef
		}
		steps = append(steps, arcadedb.ReasoningStep{
			Index: len(steps) + 1, ProviderSummary: stepSummary,
			CreatedAt: pending.createdAt, ToolCalls: tools,
		})
	}
	if len(steps) == 0 {
		return arcadedb.ReasoningTrace{}, false
	}
	trace := arcadedb.ReasoningTrace{
		IdentityID: identityID, TraceID: b.runID.String(),
		SourceRef:      sourceRef,
		ConversationID: conversationID, TurnSeq: turnSeq,
		ProviderSummary: summary, Status: arcadedb.ReasoningStatusSucceeded,
		CreatedAt: b.createdAt, TerminalAt: terminalAt.UTC(),
		Steps: steps,
	}
	b.Reset()
	return trace, true
}

func reasoningToolStatus(status string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "ok", "success", "succeeded":
		return "succeeded", true
	case "error", "failed":
		return "failed", true
	case "canceled", "cancelled":
		return "cancelled", true
	default:
		return "", false
	}
}

func reasoningArgumentDigest(arguments string) string {
	if strings.TrimSpace(arguments) == "" {
		return ""
	}
	safe := toolinvocations.RedactForLedger(arguments, toolinvocations.ArgsRawCapBytes)
	digest := sha256.Sum256([]byte(safe))
	return hex.EncodeToString(digest[:])
}

func reasoningObservation(observation string) string {
	trimmed := strings.TrimSpace(observation)
	lowered := strings.ToLower(trimmed)
	if trimmed == "" || strings.HasPrefix(lowered, "data:") || strings.Contains(lowered, ";base64,") {
		return ""
	}
	safe := strings.TrimSpace(toolinvocations.RedactForLedger(
		trimmed, toolinvocations.ResultPreviewCapBytes))
	return utf8cut.RunePrefix(safe, reasoningGraphObservationRunes)
}

func reasoningArtifactRefs(meta map[string]any) []string {
	descriptor, ok := meta["artifact"].(map[string]any)
	if !ok {
		return nil
	}
	assetID, _ := descriptor["asset_id"].(string)
	assetID = strings.TrimSpace(assetID)
	if !reasoningReferenceSegment(assetID) {
		return nil
	}
	return []string{"artifact://assets/" + assetID}
}

func reasoningEntityRefs(arguments string, fields []string) []string {
	if len(fields) == 0 || strings.TrimSpace(arguments) == "" {
		return nil
	}
	var args any
	if err := json.Unmarshal([]byte(arguments), &args); err != nil {
		return nil
	}
	wanted := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		wanted[field] = struct{}{}
	}
	seen := make(map[string]struct{}, len(fields))
	collectReasoningEntityRefs(args, wanted, seen, 0)
	refs := make([]string, 0, len(seen))
	for ref := range seen {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	return refs
}

// collectReasoningEntityRefs gathers the wanted leaf fields wherever they sit in
// the argument tree. A batch nests them two levels down (operations[].fact.subject)
// while a single upsert states them at the top, so one walker serves both rather
// than a shape-aware reader per tool.
//
// A wanted name matching something that is not an entity elsewhere in the tree is
// harmless: every ref is checked against a real Entity vertex before it can become
// a TOUCHED edge, so a stray value is dropped rather than inventing a node.
func collectReasoningEntityRefs(node any, wanted, seen map[string]struct{}, depth int) {
	if depth > reasoningGraphMaxArgumentDepth || len(seen) >= reasoningGraphMaxReferences {
		return
	}
	switch value := node.(type) {
	case map[string]any:
		for name, child := range value {
			if text, isText := child.(string); isText {
				if _, want := wanted[name]; want {
					addReasoningEntityRef(text, seen)
				}
				continue
			}
			collectReasoningEntityRefs(child, wanted, seen, depth+1)
		}
	case []any:
		for _, child := range value {
			collectReasoningEntityRefs(child, wanted, seen, depth+1)
		}
	}
}

func addReasoningEntityRef(value string, seen map[string]struct{}) {
	value = strings.TrimSpace(value)
	if value == "" || len(seen) >= reasoningGraphMaxReferences ||
		utf8.RuneCountInString(value) > reasoningGraphReferenceRunes ||
		strings.ContainsAny(value, "\r\n\x00") {
		return
	}
	seen[value] = struct{}{}
}

func reasoningReferenceSegment(value string) bool {
	if value == "" || utf8.RuneCountInString(value) > reasoningGraphReferenceRunes {
		return false
	}
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') &&
			(r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func reasoningSourceRef(conversationID string, turnSeq int) string {
	return "postgres://aura/conversations/" + conversationID + "/turns/" + strconv.Itoa(turnSeq)
}

func (r *Runner) observeReasoningGraph(tr *turnTracker, ev *agent.Event) {
	if r == nil || tr == nil || r.reasoningGraphSink == nil {
		return
	}
	tr.reasoningGraph.ObserveReasoning(ev)
}

func (r *Runner) observeReasoningTool(tr *turnTracker, ev *agent.Event) {
	if r == nil || tr == nil || r.reasoningGraphSink == nil {
		return
	}
	tr.reasoningGraph.ObserveToolInvocation(ev)
}

func (r *Runner) commitSourceTurn(ctx context.Context, tr *turnTracker, ev *agent.Event) {
	if r == nil || tr == nil || ev == nil || r.reasoningGraphSink == nil {
		return
	}
	identityID := identityctx.IdentityID(ctx)
	if identityID == "" {
		return
	}
	turnSeq, err := r.Conv.CountTurns(ctx, tr.convID)
	if err != nil {
		slog.Warn("reasoning graph source lookup failed after answer commit", "err", redact.Line(err.Error()))
		return
	}
	trace, ok := tr.reasoningGraph.CommitSourceTurn(identityID, tr.convID, turnSeq, ev.Timestamp)
	if !ok {
		return
	}
	if err := r.reasoningGraphSink.UpsertReasoningTrace(ctx, trace); err != nil {
		slog.Warn("reasoning graph delivery failed after answer commit", "err", redact.Line(err.Error()))
	}
}
