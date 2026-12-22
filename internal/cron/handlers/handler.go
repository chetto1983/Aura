// Package handlers holds the per-TaskKind scheduler handlers (D-28 / Slice 0.9):
// each TaskKind is ONE file with a Handler impl + a HandlerMeta — no central
// dispatch switch. The package is deliberately free of any internal/cron import
// (D-24 forbids the reverse-import cycle): a handler receives a plain Job value and
// returns a summary string; the cron dispatcher (internal/cron/dispatch.go) owns
// run completion, notification, and the agent_job_runs writes. agent_job mirrors
// swarm.runChild (a budgeted, tool-bound LlmAgent) WITHOUT importing internal/swarm
// (D-24): tools.Without was promoted to the tools package precisely so cron can drop
// swarm_spawn without that import.
package handlers

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
)

// TaskKind mirrors cron.TaskKind as a plain string so the handlers package stays
// free of an internal/cron import (D-24). The cron dispatcher maps its own
// cron.TaskKind onto these constants when routing.
type TaskKind string

// The task kinds; one Handler per kind (D-28). skill_ttl_sweep (D-16) is the
// Phase-11 system-seeded snippet TTL sweep.
const (
	KindReminder       TaskKind = "reminder"
	KindAgentJob       TaskKind = "agent_job"
	KindBackupPostgres TaskKind = "backup_postgres"
	KindSkillTTLSweep  TaskKind = "skill_ttl_sweep"
	KindMessage        TaskKind = "message"
	// KindMailAlert is a person's important-mail alerts. Its literal MUST equal cron.KindMailAlert.
	KindMailAlert TaskKind = "mail_alert"
	// KindMailFollow is the sweep of a person's followed mail. Its literal MUST equal
	// cron.KindMailFollow.
	KindMailFollow TaskKind = "mail_follow"
)

// HandlerMeta is the per-kind static contract (Slice 0.9): the kind it serves, its
// wall-clock budget, and whether a missed window reschedules it on recovery (D-18).
// It replaces a dispatch switch — the dispatcher reads Meta() to route and bound.
type HandlerMeta struct {
	Kind                  TaskKind
	MaxDuration           time.Duration
	ReschedulesOnRecovery bool
}

// Job is the plain-value input a Handler runs against — the cron dispatcher
// projects a claimed task + run onto this shape so the handlers package never
// imports internal/cron (D-24). Payload is the raw task payload JSON; StepBudget is
// the agent_job_runs.step_budget row value the agent_job inherits (D-24); RunID keys
// the ephemeral agent session (amendment #23).
type Job struct {
	// TaskID is the task this run belongs to: a message finds its reviewed draft by it.
	TaskID     string
	Payload    []byte
	StepBudget int
	RunID      string
	// MissedSince is non-zero only for a boot catch-up run (D-18): the original
	// slipped fire. The backup handler emits the SC#3 missed-past-the-window alert
	// from it; a zero value means this is a normal on-time run.
	MissedSince time.Time
	// OriginConversationID is the conversation UUID the task was scheduled from (may be
	// empty for a task with no origin). It is the gateway ledger key for a headless
	// agent_job so a mutating denial is durably recorded on a real conversation UUID
	// (Open Q1) — the flat "agent_job-<runID>" session never keys the ledger.
	OriginConversationID string
	// Tell sets the notification's and the origin record's text for this run, leaving the
	// returned summary to the ledger. Nil outside the dispatcher.
	Tell func(notice, record string)
	// Offer sets the answer buttons that go out with the told notice. Nil where the notice shows none:
	// outside the dispatcher, and on stdout.
	Offer func(buttons []Button)
}

// Button is one answer a notice offers: the label the person sees and the data its press carries.
type Button struct {
	Text string
	Data string
}

// Handler is the per-kind unit of work (Slice 0.9: Handler ~ a small Run seam, not
// the full agent.Agent — a handler may itself CONSTRUCT an agent.Agent, e.g.
// agent_job). Run returns the audit summary written to agent_job_runs.summary plus a
// terminal error (nil on success). A handler NEVER blocks on human input — agent_job
// auto-rejects ask_user (D-25).
type Handler interface {
	Meta() HandlerMeta
	Run(ctx context.Context, job Job) (summary string, err error)
}

// identityLLMResolver is the consumer-side port onto
// internal/runner.IdentityLLMResolver, mirroring internal/swarm's own port of the
// same shape (swarm_llm_resolve.go): resolve identityID's own RuntimeSnapshot.
// Declared here rather than importing internal/runner so this package's D-24
// import-cycle discipline holds; *runner.IdentityLLMResolver satisfies it
// structurally.
type identityLLMResolver interface {
	SnapshotFor(ctx context.Context, identityID string) (llm.RuntimeSnapshot, error)
}

// AgentDeps carries the shared runtime an agent_job needs to construct its ephemeral
// LlmAgent (mirroring swarm.RunConfig): the LLM client + config, the PARENT tool
// registry (the agent_job runs the registry minus swarm_spawn, D-13), and the
// sidecar knobs. It is plain composition — no internal/cron types.
type AgentDeps struct {
	// Resolver, when non-nil, resolves the job's OWNING identity's own LLM
	// credential (CRED-07/D-11): a scheduled run is headless and has no HTTP
	// principal, so the identity comes from identityctx.IdentityID(ctx) — set by
	// cron's scheduledOperationContext from the task row BEFORE Run is ever
	// called, not from any per-request principal. AgentJobHandler.resolveLLM is
	// the one place Resolver/Runtime/Client are read; see that method for the
	// full priority and the fail-closed case (T-02-08b).
	Resolver   identityLLMResolver
	Client     llm.Client
	LLM        llm.Config
	Runtime    *llm.Runtime
	Registry   *tools.Registry
	PreviewCap int
	RunDir     string
	// Workspace is the shell workspace path announced in the per-turn tail hint
	// (#52/D-41) — without it a scheduled agent never learns where deliverables go.
	// Empty defaults to the process cwd in newAgentWorker, mirroring runner.New.
	Workspace string
	// MaxDuration bounds the whole agent_job wall-clock (D-11 swarm-child analog); 0
	// disables the soft wall budget (the Budget's own wallclock still applies).
	MaxDuration time.Duration
	// Gateway is the Phase-35 policy PEP the ephemeral agent_job agent runs under. A
	// headless job has no interactive responder, so a gated call with no "always" grant is
	// denied with guidance and leaves a durable decision-fact keyed on the originating
	// conversation UUID (Open Q1). nil is an Allow no-op.
	Gateway *gateway.Gateway
	// Consents is the task's consent: a run may call only what its task was approved for, and a
	// run with no consent source does not run (agentjob_consent.go).
	Consents TaskConsents
	// Timezones and Location give the job's clock the identity's zone, then the deployment's
	// (AURA_TIMEZONE). Without them the clock is the process zone, UTC in the appliance.
	Timezones jobTimezones
	Location  *time.Location
}

// jobTimezones is the identity's own zone, the seam the runner's ProfileProvider also reads.
type jobTimezones interface {
	Timezone(ctx context.Context, identityID string) string
}

// clockLocation is the zone the job's clock is rendered in, resolved as runner.turnLocation
// resolves an interactive turn's.
func (d AgentDeps) clockLocation(ctx context.Context) *time.Location {
	return jobLocation(ctx, d.Timezones, d.Location)
}

// jobLocation is the zone of the identity on ctx, else fallback: a job's clock and a sent
// message's time are read where the operator is.
func jobLocation(ctx context.Context, tz jobTimezones, fallback *time.Location) *time.Location {
	if tz != nil {
		if id := identityctx.IdentityID(ctx); id != "" {
			if zone := strings.TrimSpace(tz.Timezone(ctx, id)); zone != "" {
				return tools.LocationOrUTC(zone)
			}
		}
	}
	return fallback
}

// childRegistry is the agent_job's tool registry: the full parent registry MINUS
// swarm_spawn (D-13). ask_user STAYS (D-25 wants the model to see the rejection).
// Promoted tools.Without keeps internal/swarm out of the import graph (D-24).
func childRegistry(parent *tools.Registry) *tools.Registry {
	return tools.Without(parent, "swarm_spawn")
}

// newAgentWorker constructs the ephemeral LlmAgent for one agent_job turn, mirroring
// swarm.runChild's NewLlmAgent construction VERBATIM except for the FLAT ephemeral
// SessionID (amendment #23: agent_job-<runID>, no DB-backed history). The id names the
// sidecar directory of a long tool result, whose grammar is [A-Za-z0-9_-]: as
// "agent_job:<runID>" every scheduled web_fetch failed on the lab VM, 2026-10-14. prior carries
// any resume turns (the ask_user auto-reject inject-and-continue, D-25); on the first
// turn it is just the goal user turn. client/cfg are ALREADY resolved by the caller's
// resolveLLM (AgentJobHandler.resolveLLM, agentjob.go) — this function no longer
// reads deps.Client/deps.LLM/deps.Runtime itself (T-02-08b: that two-step fallback
// read is the boot-time-capture hole this plan closes), so a nil client here means
// the caller's own resolution failed to fail closed, which is a bug at the call site.
func newAgentWorker(deps AgentDeps, client llm.Client, cfg llm.Config, loc *time.Location, runID, ledgerConvID string, prior []llm.Message) *agent.LlmAgent {
	// The workspace announced in the tail hint mirrors runner.New: shell_exec and
	// the fs tools with an empty WorkspaceRoot resolve against the process cwd, so
	// the hint must name exactly that when no explicit workspace is configured.
	ws := deps.Workspace
	if ws == "" {
		if wd, err := os.Getwd(); err == nil {
			ws = filepath.ToSlash(wd)
		}
	}
	return agent.NewLlmAgent(agent.LlmAgentConfig{
		Client:     client,
		LLM:        cfg,
		Registry:   childRegistry(deps.Registry),
		PreviewCap: deps.PreviewCap,
		RunDir:     deps.RunDir,
		SessionID:  "agent_job-" + runID,
		// The gateway ledger key is the ORIGINATING conversation UUID, NOT the flat
		// "agent_job-<runID>" SessionID above (uuid.Parse fails on it) (Open Q1).
		LedgerConversationID: ledgerConvID,
		OriginConversationID: ledgerConvID,
		Gateway:              deps.Gateway,
		Workspace:            ws,
		Location:             loc,
		UserTurns:            prior,
	})
}
