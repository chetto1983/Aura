// gateway.go holds the Gateway PEP's core types: the struct + constructor, the
// narrow reservationStore ledger seam, and the Decision/Verdict/ReservationKey/
// ErrDenied vocabulary. The enforcement logic lives in decide.go (the PEP) and
// review.go (what a call needs). This file is DB-free beyond the store
// seam; classification is delegated to classify.go (35-01), enforcement to the
// profile branch in decide.go — kept separate per D-02d.
package gateway

import (
	"context"

	"go.opentelemetry.io/otel/metric"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/scoring"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// reservationStore is the narrow append-only ledger seam the Gateway records
// decision-facts and reservations through. *toolinvocations.Store satisfies it.
//   - Insert: the read-only decision-fact and the degraded_deny terminal fact.
//   - Reserve: the synchronous fatal-on-failure pre-execution reservation whose
//     rows-affected count is the GATE-04 idempotency key (rows==1 acquire / rows==0
//     replay / err deny).
//   - GetEnd: the replay fetch for a rows==0 duplicate (Reserve already calls it, but
//     the seam exposes it so the reconciler/tests can query an end fact directly).
type reservationStore interface {
	Insert(ctx context.Context, e toolinvocations.Event) error
	Reserve(ctx context.Context, start toolinvocations.Event) (acquired bool, replay *toolinvocations.Event, err error)
	GetEnd(ctx context.Context, conversationID, requestID, toolCallID string) (*toolinvocations.Event, error)
}

type rejectionRegistry interface {
	MarkRejected(context.Context, idempotency.RejectRequest) error
}

// Decision is the gateway's verdict on a single tool dispatch.
type Decision string

const (
	// Allow lets the dispatch proceed to tool.Execute (unrecorded under the dev profiles,
	// a recorded decision-fact under the strict profiles).
	Allow Decision = "allow"
	// Deny blocks the dispatch: execTool returns *ErrDenied instead of executing.
	Deny Decision = "deny"
)

// Verdict carries the Decide outcome. OperatorID names who answered for the call: the
// operator of an accept of the parked call or of a standing grant. Plan 35-04 folds it into
// the SINGLE reservation start Meta, so an operator-approved call is recorded exactly once by
// its reservation — never by a second competing ledger write (D-03 point 2).
type Verdict struct {
	Decision   Decision
	Tier       scoring.RiskTier
	Reason     string
	OperatorID string
	// Refusal marks the Deny that is the policy's answer — the identity's deny rule, no
	// approver to ask, or a send no review covers — as opposed to a fault in the gateway's own
	// bookkeeping. Only a refusal writes the deny fact, so it is the one deny a reload can tell
	// apart.
	Refusal bool
	// RefusalCode names a refusal's reason, one of the Refusal* codes, the same word its deny
	// fact records: a scheduled run names each refused call by it when it settles failed.
	RefusalCode string
	// Scope is set on an Allow that a STANDING grant produced (amendment #127) — a
	// ScopeSession or ScopeAlways the operator granted on an earlier accept — and on one an
	// operator's accept of the parked call authorized (tools.ApprovedCall), with the scope that
	// accept chose. It rides the reservation start's Meta so the audit trail says which answer
	// let the call through.
	Scope ApprovalScope
	// Replay is non-nil ONLY when Reserve found the (conv,req,toolCall) slot already
	// held (rows==0): it carries the recorded outcome so execTool returns it WITHOUT
	// re-invoking tool.Execute (GATE-04 idempotency — a duplicate/retried mutating call,
	// approved or auto-allowed, applies its side effect exactly once).
	Replay *tools.ToolResult
	// OperationDecision records the shared registry outcome. Acquired tells the
	// executor it owns completion/indeterminate transition responsibility.
	OperationDecision idempotency.Decision
	// OperationClaimToken fences terminal writes to the acquired generation.
	OperationClaimToken idempotency.ClaimToken
	// OperationRejection is non-nil when a prior deterministic no-effect
	// failure is replayed. It is returned as an error, never as ToolResult.
	OperationRejection *idempotency.ReplayResult
}

// ReservationKey is the ledger triple the decision-fact is keyed on. It is ALWAYS
// the ORIGINATING conversation UUID (runner convID / swarm RunConfig.ConvID / cron
// OriginConversationID) + request_id + tool_call_id — a headless flat session
// (`<conv>-swarm-w<i>`, `agent_job-<runID>`) never keys the ledger (Open Q1 full
// enforcement).
type ReservationKey struct {
	ConversationID string
	RequestID      string
	ToolCallID     string
}

// ErrDenied is the typed error execTool returns when the gateway denies a dispatch.
// The mutating tool is NOT executed — Decide returns before tool.Execute.
type ErrDenied struct {
	Reason      string
	Tier        scoring.RiskTier
	Refusal     bool
	RefusalCode string
}

// The refusal codes: the reason a deny fact records, and Verdict.RefusalCode.
const (
	RefusalPolicy          = "policy"
	RefusalNoApprover      = "no_approver"
	RefusalNotParked       = "approval_not_parked"
	RefusalMessageReview   = "message_review"
	RefusalUnconfirmedSend = "unconfirmed_send"
	RefusalSentAlready     = "sent_already"
	RefusalOutsideConsent  = "outside_consent"
	RefusalRecipient       = "recipient"
)

// ErrOperationRejected is the replay of a terminal domain rejection.
type ErrOperationRejected struct {
	Reason string
}

func (e *ErrOperationRejected) Error() string {
	if e == nil || e.Reason == "" {
		return "operation was rejected"
	}
	return "operation was rejected: " + e.Reason
}

// Error renders the denial as a control-plane string the model sees as a tool error.
func (e *ErrDenied) Error() string {
	if e.Reason == "" {
		return "tool dispatch denied by policy"
	}
	return "tool dispatch denied by policy: " + e.Reason
}

// Gateway is the single in-process policy-enforcement point (GATE-01). It holds the
// resolved runtime profile, the append-only ledger seam, and the session grants; the agent
// stays DB-free by delegating to it (mirroring how LlmAgent holds *HookManager). A nil
// *Gateway is an Allow no-op — dev-parity for tests/standalone construction.
type Gateway struct {
	profile    config.RuntimeProfile
	store      reservationStore
	operations idempotency.Registry
	approvals  *GatewayApprovals // the in-memory ScopeSession grants (amendment #127)
	grants     grantStore        // durable ScopeAlways grants (amendment #127); nil = the two in-memory scopes only
	policies   policyStore       // durable ask/deny narrowing (prd.md §5, 2026-10-09); nil = no policy

	unconfirmed unconfirmedSends // the messages that may have gone out, until the person writes

	policyDecisions metric.Int64Counter
	consentRefusals metric.Int64Counter
}

// New builds a Gateway over the resolved runtime profile and the append-only tool
// invocation ledger. The composition root constructs exactly one and injects it at
// the three NewLlmAgent roots (runner, swarm, cron). It always owns a fresh
// GatewayApprovals, so a session grant has somewhere to live.
func New(profile config.RuntimeProfile, store reservationStore) *Gateway {
	return &Gateway{profile: profile, store: store, approvals: NewGatewayApprovals(),
		policyDecisions: policyDecisions, consentRefusals: consentRefusals}
}

// OwnsToolStartRows reports whether this gateway writes the ledger's `start` row for a tool
// call, which it does exactly when it reserves — i.e. under a strict profile.
//
// The ledger observer MUST NOT write that row when this is true. Reserve INSERTs the start
// under the UNIQUE (conversation_id, request_id, tool_call_id, event_kind) index with ON
// CONFLICT DO NOTHING and reads the rows-affected count AS the idempotency key (GATE-03/04),
// so a second writer destroys the key: the gateway reads its own conflict as "someone already
// holds this slot" and refuses to run the tool. Exposed here rather than passed as a separate
// flag so the fact cannot drift from the behaviour it describes.
func (g *Gateway) OwnsToolStartRows() bool {
	return g != nil && g.store != nil && g.profile.Strict()
}

// SetOperationRegistry wires the one process-wide registry constructed by the
// composition root. Nil preserves legacy standalone/dev behavior.
func (g *Gateway) SetOperationRegistry(registry idempotency.Registry) {
	if g != nil {
		g.operations = registry
	}
}

// EvictSession drops a conversation's session grants and unconfirmed sends (R-41) so a long-running serve daemon
// does not retain them across conversations. The gateway ledger lives OUTSIDE the tool
// registry, so the runner's registry-ranging SessionEvictor loop cannot reach it — this
// explicit call is required. A nil Gateway is a no-op.
func (g *Gateway) EvictSession(convID string) {
	if g == nil {
		return
	}
	g.approvals.Evict(convID)
	g.unconfirmed.evict(convID)
}

// ForgetSessionGrants drops a conversation's session grants alone. Its unconfirmed sends stay: they
// are what stops a message from going twice.
func (g *Gateway) ForgetSessionGrants(convID string) {
	if g != nil {
		g.approvals.Evict(convID)
	}
}
