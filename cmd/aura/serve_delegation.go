// serve_delegation.go wires the SWARM-03/09 background delegation claim loop, the resume of parked
// workers and the answers of ended jobs into the daemon composition root. Split from serve.go
// (boot/lifecycle) to keep it off the 600-LOC ceiling, mirroring serve_dispatch.go's own split
// rationale.
package main

import (
	"context"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/channels"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/swarm"
)

// runtimeDelegationWorkerIDPrefix names the delegation claim loop's per-identity
// worker id, distinct from the asset-processing worker's own prefix so a
// locked_by column value unambiguously identifies which loop holds a lease.
const runtimeDelegationWorkerIDPrefix = "aura-swarm-delegation"

// runtimeDelegationBatchSize bounds one pass over one identity's parked or ended jobs.
const runtimeDelegationBatchSize = 20

type delegationAnsweredRejector struct {
	store *documents.PostgresIngestionJobStore
}

func (a delegationAnsweredRejector) RejectAnsweredDelegation(ctx context.Context, req swarm.RejectAnsweredDelegationRequest) (bool, error) {
	return a.store.RejectAnsweredDelegation(ctx, documents.RejectAnsweredDelegationRequest{
		IdentityID: req.IdentityID, JobID: req.JobID, PendingActionID: req.PendingActionID,
		ErrorCode: req.ErrorCode, ErrorMessage: req.ErrorMessage,
	})
}

var _ swarm.AnsweredDelegationRejector = delegationAnsweredRejector{}

type delegationWakeProcessor struct {
	delivery   *swarm.DelegationDelivery
	identityID string
}

func (p delegationWakeProcessor) ProcessOnce(ctx context.Context) (int, error) {
	return p.delivery.WakeEndedJobs(identityctx.WithIdentityID(ctx, p.identityID), p.identityID, runtimeDelegationBatchSize)
}

// swarmJobControls stops the background jobs of a chat of anyone's, on the shared stores.
func swarmJobControls(chat *chatEnv) swarm.JobControls {
	return swarm.JobControls{Pool: chat.pool, Jobs: documents.NewPostgresIngestionJobStore(chat.pool), Pauses: chat.pause, Steer: chat.steer}
}

// newDelegationDelivery is what brings the workers' reports to the person. Without a queue nothing is
// sent out (buildRegistry), and the delivery stays empty.
func newDelegationDelivery(chat *chatEnv, reg *channels.Registry, cockpit func(ctx context.Context, identityID, conversationID, fanoutKey string) (bool, error)) *swarm.DelegationDelivery {
	chats := conversationRecorder{store: chat.conv, runner: chat.run, telegram: telegram.New(chat.pool)}
	delivery := &swarm.DelegationDelivery{}
	inbox := jobInboxOrNil(chat.pool, chat.steer, chat.conv, chat.locale())
	if inbox == nil || cockpit == nil {
		return delivery
	}
	answers := jobAnswers{inbox: inbox, chats: chats, cockpit: cockpit}
	if reg != nil {
		answers.channel = reg
		delivery.Asked = askInChannel(reg)
	}
	delivery.Results, delivery.Resume = chat.steer, answers.start
	return delivery
}

// newRuntimeDelegationWorker builds the resident delegation claim loop on the
// SAME runtimeProcessingWorkers container (same context, same shutdown — no
// second scheduler), reusing
// runtimeTenantIngestionProcessor's identity-enumeration wrapper VERBATIM
// (asset_processing_worker.go) so the SAME per-identity shape drains the
// delegation queue instead of a single hardcoded identity — this daemon may be
// multi-tenant (Authula). The claim loop, the resume observer and the wake of
// ended jobs read only the identities their heat warms between sweeps; the returned
// wakes are those heats, for the process's listener (serve.go). worker is the
// static per-daemon RunConfig template (client/LLM/registry/gateway/Cfg)
// runChild needs; ConvID and Depth are overridden per claimed job from its
// payload (DelegationClaimLoop.runWithHeartbeat).
//
// delivery brings the reports to the person (newDelegationDelivery). A nil
// pool (no Postgres configured) yields a no-op set of workers, matching
// newRuntimeAssetProcessingWorker's own degrade.
func newRuntimeDelegationWorker(chat *chatEnv, delivery *swarm.DelegationDelivery, controls *agui.RunRegistry) *runtimeProcessingWorkers {
	if chat == nil || chat.pool == nil || chat.cfg == nil {
		return &runtimeProcessingWorkers{}
	}
	store := documents.NewPostgresIngestionJobStore(chat.pool)
	leaseDuration := time.Duration(chat.cfg.SwarmDelegationLeaseSec) * time.Second
	pollInterval := time.Duration(chat.cfg.SwarmDelegationPollSec) * time.Second
	// resolver is read into a concrete-typed local BEFORE it reaches the
	// interface-typed RunConfig.Resolver field below (#2924-class trap, per
	// 02-04's own key-decisions): identityLLMResolver returns a typed
	// *runner.IdentityLLMResolver, and assigning a nil ONE of those directly into
	// an interface field would box it into a NON-nil interface value —
	// resolveWorkerLLM's `rc.Resolver != nil` check would then wrongly treat a
	// disabled resolver (no AURA_AUTHULA_SECRET) as configured. Comparing the
	// concrete pointer here, before it is ever assigned to the interface field,
	// keeps RunConfig.Resolver a genuinely nil interface when disabled.
	resolver := identityLLMResolver(chat)
	workerTemplate := swarm.RunConfig{
		// Client/LLM are deliberately NOT set here (T-02-08b/D-11): the old
		// chat.client/chat.cfg.LLM boot-time capture is exactly the deployment-key
		// fallback CRED-07 forbids reaching for when a delegation worker's own
		// resolution fails. Resolver+IdentityID (set per-job in
		// delegation_run.go's runWithHeartbeat) resolves the JOB's owning
		// identity; Runtime is the process-wide secondary for when no Resolver is
		// wired.
		Runtime:        chat.llmRuntime,
		Cfg:            *chat.cfg,
		ParentRegistry: chat.reg,
		Gateway:        chat.gateway,
		Steer:          chat.steer,
	}
	if resolver != nil {
		workerTemplate.Resolver = resolver
	}
	if controls != nil {
		workerTemplate.Controls = controls
	}
	// pauseParker is 51-06b Task 1's one-transaction seam: a claimed job's
	// AwaitingInput report opens its own attributed pause AND parks its row
	// atomically (delegation_pause_committer.go), mirroring
	// runner.PoolResumeCommitter's own cross-store tx composition.
	pauseParker := newDelegationPauseCommitter(chat.pool, chat.pause, store)
	claimLoop := &runtimeTenantIngestionProcessor{
		identities:     identity.New(chat.pool),
		width:          1,
		workerIDPrefix: runtimeDelegationWorkerIDPrefix,
		retainWorkers:  true,
		// A retry falls due its backoff after its status change, and a slot frees just after its
		// job's last write: neither notifies, so a wake keeps the identity warm past both.
		heat: newIdentityHeat(swarm.DelegationRetryBackoff + pollInterval),
		worker: func(identityID, workerID string) runtimeIngestionProcessor {
			loop := swarm.NewDelegationClaimLoop(store, delivery, pauseParker, identityID, workerTemplate, leaseDuration)
			loop.WorkerID = workerID
			loop.BatchSize = max(chat.cfg.MaxSwarmConcurrent, 1)
			return loop
		},
	}
	// resumeObserver is 51-06b Task 2: it watches for delegation pauses that have been
	// answered through the SAME generic /api/approvals -> Runner.SubmitAnswer bridge
	// every other pause resolves through, and returns their parked queue row to
	// claimable exactly once -- it does not answer pauses and does not run the worker,
	// riding the SAME runtimeTenantIngestionProcessor identity-enumeration wrapper as
	// the claim loop above (no second scheduler).
	resumeObserver := &runtimeTenantIngestionProcessor{
		identities:     identity.New(chat.pool),
		width:          1,
		workerIDPrefix: runtimeDelegationWorkerIDPrefix + "-resume",
		heat:           newIdentityHeat(0),
		worker: func(identityID, workerID string) runtimeIngestionProcessor {
			observer := swarm.NewDelegationResumeObserver(store)
			observer.Rejector = delegationAnsweredRejector{store: store}
			if delivery != nil {
				observer.Results = delivery.Results
			}
			return delegationResumeObserverAdapter{
				observer:   observer,
				identityID: identityID,
			}
		},
	}
	// pauseSweep is 51-06b Task 3: it expires background-worker pauses past
	// AURA_ASKUSER_PAUSE_TTL_SEC and takes their parked queue row with them (D-08
	// extended to the queue row), riding the SAME identity-enumeration wrapper as the
	// claim loop and resume observer above -- one lifecycle, one shutdown-cancellable
	// context, no second scheduler. Its tick is approvalExpiryInterval(ttl), the SAME
	// cadence the approval sweep derives from the same knob; a ttl <= 0 yields interval
	// 0, which runtimeIngestionWorker.Start treats as "never start" -- the shipped
	// "TTL <= 0 disables expiry" precedent, reached through the existing guard.
	pauseTTL := time.Duration(chat.cfg.AskUser.PauseTTLSec) * time.Second
	pauseExpirer := runner.NewPoolWorkerPauseExpirer(chat.pool, chat.pause, workerPauseQueueAdapter{store: store})
	pauseSweep := &runtimeTenantIngestionProcessor{
		identities:     identity.New(chat.pool),
		width:          1,
		workerIDPrefix: runtimeDelegationWorkerIDPrefix + "-pause-sweep",
		worker: func(identityID, _ string) runtimeIngestionProcessor {
			return workerPauseSweepAdapter{
				run:        chat.run,
				identityID: identityID,
				ttl:        pauseTTL,
				deps:       runner.WorkerPauseSweepDeps{Lister: workerPauseListerAdapter{store: store}, Expirer: pauseExpirer},
			}
		},
	}
	coordinator := &runtimeTenantIngestionProcessor{
		identities: identity.New(chat.pool), width: 1,
		workerIDPrefix: runtimeDelegationWorkerIDPrefix + "-coordinator",
		heat:           newIdentityHeat(0),
		worker: func(owner, _ string) runtimeIngestionProcessor {
			return delegationWakeProcessor{delivery: delivery, identityID: owner}
		},
	}
	return &runtimeProcessingWorkers{
		workers: []*runtimeIngestionWorker{
			newRuntimeIngestionWorker("delegation claim loop", claimLoop, pollInterval),
			newRuntimeIngestionWorker("delegation resume observer", resumeObserver, pollInterval),
			newRuntimeIngestionWorker("delegation coordinator", coordinator, pollInterval),
			newRuntimeIngestionWorker("worker pause sweep", pauseSweep, approvalExpiryInterval(pauseTTL)),
		},
		wakes: map[string][]*identityHeat{
			documents.IngestionJobsChannel: {claimLoop.heat, resumeObserver.heat, coordinator.heat},
		},
	}
}

// runtimeWorkerPauseSweepBatchSize bounds one ExpireWorkerPauses pass per identity
// (51-06b Task 3) -- the same width the resume observer uses.
const runtimeWorkerPauseSweepBatchSize = runtimeDelegationBatchSize

// workerPauseSweepAdapter binds *runner.Runner.ExpireWorkerPauses' explicit-identity,
// explicit-deps signature onto the ctx-only runtimeIngestionProcessor shape
// runtimeTenantIngestionProcessor's per-identity worker factory expects -- mirroring
// delegationResumeObserverAdapter's own binding shape below.
type workerPauseSweepAdapter struct {
	run        *runner.Runner
	identityID string
	ttl        time.Duration
	deps       runner.WorkerPauseSweepDeps
}

func (a workerPauseSweepAdapter) ProcessOnce(ctx context.Context) (int, error) {
	return a.run.ExpireWorkerPauses(ctx, a.deps, a.identityID, time.Now(), a.ttl, runtimeWorkerPauseSweepBatchSize)
}

// workerPauseListerAdapter adapts *documents.PostgresIngestionJobStore.
// ListExpiredAwaitingInput onto runner.WorkerPauseLister: the two packages declare
// their row types independently (internal/runner must not import internal/documents
// for one sweep), so this is the ONE translation.
// OwningWorkerID is the job id by construction (51-06b Task 1 parks with
// OwningWorkerID = job.ID), so the mapping restates that rather than re-reading it.
type workerPauseListerAdapter struct {
	store *documents.PostgresIngestionJobStore
}

func (a workerPauseListerAdapter) ListExpiredWorkerPauses(ctx context.Context, identityID string, cutoff time.Time, limit int) ([]runner.ExpiredWorkerPause, error) {
	rows, err := a.store.ListExpiredAwaitingInput(ctx, identityID, cutoff, limit)
	if err != nil {
		return nil, err
	}
	out := make([]runner.ExpiredWorkerPause, 0, len(rows))
	for _, r := range rows {
		out = append(out, runner.ExpiredWorkerPause{
			JobID:      r.JobID,
			IdentityID: r.IdentityID,
			Pause: askuser.Pending{
				Token:           r.PauseToken,
				ConversationID:  r.ConversationID,
				Kind:            r.Kind,
				Question:        r.Question,
				ToolCallID:      r.ToolCallID,
				PendingActionID: r.PendingActionID,
				OwningWorkerID:  r.JobID,
			},
		})
	}
	return out, nil
}

var _ runner.WorkerPauseLister = workerPauseListerAdapter{}

// workerPauseQueueAdapter adapts the Tx-bound
// *documents.PostgresIngestionJobStore.ResolveIngestionJobAwaitingInputTx onto
// runner.WorkerPauseQueueResolver, so PoolWorkerPauseExpirer resolves the parked row
// on ITS transaction (the pause claim and the row die together, D-08), and queues the
// expired question as a part of its job that did not work: the job's answer says it.
type workerPauseQueueAdapter struct {
	store *documents.PostgresIngestionJobStore
}

func (a workerPauseQueueAdapter) ResolveAwaitingInputTx(ctx context.Context, q *sqlc.Queries, identityID, jobID, errorMessage string) (bool, error) {
	payload, resolved, err := a.store.ResolveIngestionJobAwaitingInputTx(ctx, q, documents.ResolveAwaitingInputRequest{
		IdentityID: identityID, JobID: jobID, ErrorMessage: errorMessage,
	})
	if err != nil || !resolved {
		return false, err
	}
	result, err := swarm.ExpiredQuestion(identityID, jobID, payload, errorMessage)
	if err != nil {
		return false, err
	}
	return true, steer.PushJobResultTx(ctx, q, result)
}

var _ runner.WorkerPauseQueueResolver = workerPauseQueueAdapter{}

// delegationResumeObserverAdapter binds *swarm.DelegationResumeObserver's explicit-
// identity ProcessOnce(ctx, identityID, limit) onto the ctx-only runtimeIngestionProcessor
// shape runtimeTenantIngestionProcessor's per-identity worker factory expects.
type delegationResumeObserverAdapter struct {
	observer   *swarm.DelegationResumeObserver
	identityID string
}

func (a delegationResumeObserverAdapter) ProcessOnce(ctx context.Context) (int, error) {
	return a.observer.ProcessOnce(ctx, a.identityID, runtimeDelegationBatchSize)
}
