package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	runtimeIngestionWorkerID          = "aura-asset-processing"
	runtimeIngestionPollInterval      = time.Second
	runtimeIngestionWorkerStopTimeout = 30 * time.Second
)

type runtimeIngestionProcessor interface {
	ProcessOnce(context.Context) (int, error)
}

type runtimeIdentityLister interface {
	ListIdentities(context.Context) ([]identity.Identity, error)
}

type runtimeIdentityProcessorFactory func(identityID, workerID string) runtimeIngestionProcessor

// runtimeTenantIngestionProcessor enumerates typed identity rows outside RLS,
// then hands each claim/mutation to an owner-scoped ingestion worker. The task
// queue is round-robin and its fixed consumer count is the actual global worker
// width, including when one identity owns every pending job.
type runtimeTenantIngestionProcessor struct {
	identities     runtimeIdentityLister
	worker         runtimeIdentityProcessorFactory
	width          int
	workerIDPrefix string
	retainWorkers  bool
	// heat, when set, limits a pass to the warm identities between sweeps (identity_heat.go);
	// without it every pass reads every active identity.
	heat     *identityHeat
	workerMu sync.Mutex
	retained map[runtimeWorkerKey]runtimeIngestionProcessor
}

type runtimeIngestionWorker struct {
	// name says which loop failed, in the log.
	name      string
	processor runtimeIngestionProcessor
	interval  time.Duration
	// interruptible cancels the pass in flight when the worker stops, for one that loses nothing by it.
	interruptible bool

	wg   sync.WaitGroup
	stop chan struct{}
	once sync.Once
}

func newRuntimeAssetProcessingWorker(
	cfg *config.Config,
	pool *pgxpool.Pool,
	accepted acceptedAssetProcessor,
	batchSize int,
	chats *runner.IdentityLLMResolver,
	keeper pictureKeeper,
	files agui.FileObjectOpener,
) *runtimeProcessingWorkers {
	if pool == nil || accepted == nil {
		return &runtimeProcessingWorkers{}
	}
	store := documents.NewPostgresIngestionJobStore(pool)
	ingestion := &runtimeTenantIngestionProcessor{
		identities: identity.New(pool),
		width:      batchSize,
		heat:       newIdentityHeat(0),
		worker: func(identityID, workerID string) runtimeIngestionProcessor {
			return newRuntimeProcessingJobWorker(
				store, accepted, identityID, workerID, cfg.AssetProcessingLeaseDuration,
			)
		},
	}
	// Erasure no longer has a loop here. It used to get its OWN, so a long conversion
	// could not postpone an erasure claim into a retention breach -- but the convert is
	// gone with the in-process pipeline, and removing a document is now the reconciler's
	// job: CocoIndex deletes the rows projecting an object once the object leaves the
	// bucket, in the same pass that would have added it.
	//
	// This is a CONTRACT CHANGE, not a cleanup. PRD amendment #114 names durable erasure as
	// a guarantee and #118 keeps it "in full", so erasure moving from a fenced, retrying,
	// multi-store proof to eventual reconciliation has to be amended into the PRD and
	// proven by #115's delete / Garage-absence / post-delete-non-recall checks.
	workers := []*runtimeIngestionWorker{
		newRuntimeIngestionWorker("asset processing worker", ingestion, runtimeIngestionPollInterval),
	}
	wakes := map[string][]*identityHeat{documents.IngestionJobsChannel: {ingestion.heat}}
	if fields := newRuntimeDocumentFields(cfg, "document fields pass"); fields != nil {
		fields.WithOwnNames(ownNames(profilesOf(pool))).WithDelivered(assets.NewStore(pool).AgentObjectKeys)
		fillHeat, pictureHeat := newIdentityHeat(0), newIdentityHeat(0)
		pass := &runtimeTenantIngestionProcessor{
			identities:     identity.New(pool),
			width:          1,
			workerIDPrefix: "aura-document-fields",
			heat:           newIdentityHeat(documentFieldsWindow),
			worker: func(identityID, _ string) runtimeIngestionProcessor {
				return documentFieldsPass{identityID: identityID, fields: fields, wakes: []*identityHeat{fillHeat, pictureHeat}}
			},
		}
		papers := newDocumentPapers(cfg, pool, fields, fillHeat, chats)
		workers = append(workers, newRuntimeIngestionWorker("document fields pass", pass, runtimeIngestionPollInterval),
			newDocumentFillWorker(papers, newDocumentPictures(pool, fields, keeper, files, papers, pictureHeat)))
		wakes[objectstore.ChangesChannel] = []*identityHeat{pass.heat}
	}
	return &runtimeProcessingWorkers{workers: workers, wakes: wakes}
}

// wakeListener runs the process's one LISTEN connection for the heats of every set, or is nil when
// there is no heat to warm.
func wakeListener(pool *pgxpool.Pool, sets ...map[string][]*identityHeat) func(context.Context) {
	channels, listening, wake := wakeDispatch(sets...)
	if len(channels) == 0 {
		return nil
	}
	return func(ctx context.Context) { _ = db.Listen(ctx, pool, channels, listening, wake) }
}

// wakeDispatch warms every heat of a channel on its notifications, and makes every heat sweep
// whenever the listener starts listening, for the notifications sent while it was not.
func wakeDispatch(sets ...map[string][]*identityHeat) (channels []string, listening func(), wake func(channel, identityID string)) {
	wakes := make(map[string][]*identityHeat)
	for _, set := range sets {
		for channel, heats := range set {
			wakes[channel] = append(wakes[channel], heats...)
		}
	}
	listening = func() {
		for _, heats := range wakes {
			for _, heat := range heats {
				heat.resweep()
			}
		}
	}
	wake = func(channel, identityID string) {
		for _, heat := range wakes[channel] {
			heat.Wake(identityID)
		}
	}
	return slices.Sorted(maps.Keys(wakes)), listening, wake
}

// runtimeProcessingWorkers drives independent polling loops so a long-running pass in
// one plane cannot starve another. Stop fans out and joins concurrently, so the drain
// bound is one worker's timeout rather than their sum.
type runtimeProcessingWorkers struct {
	workers []*runtimeIngestionWorker
	// wakes are the heats the workers read, by channel, for the process's listener to warm.
	wakes map[string][]*identityHeat
	// listen, when set, runs until its context ends and warms heats: serve gives it to the set
	// that starts first and stops first.
	listen    func(context.Context)
	listening sync.WaitGroup
	cancel    context.CancelFunc
}

func (w *runtimeProcessingWorkers) Start(ctx context.Context) {
	if w == nil {
		return
	}
	if w.listen != nil && w.cancel == nil {
		var listenCtx context.Context
		listenCtx, w.cancel = context.WithCancel(ctx)
		w.listening.Go(func() { w.listen(listenCtx) })
	}
	for _, worker := range w.workers {
		worker.Start(ctx)
	}
}

func (w *runtimeProcessingWorkers) Stop() {
	if w == nil {
		return
	}
	if w.cancel != nil {
		w.cancel()
		w.listening.Wait()
	}
	var stopping sync.WaitGroup
	for _, worker := range w.workers {
		stopping.Go(worker.Stop)
	}
	stopping.Wait()
}

// newRuntimeProcessingJobWorker dispatches durable ingestion jobs. Asset processing is
// the only job type left: the document_embed type went away with chunk embedding, and
// any row still queued under it dead-letters with handler_missing rather than silently
// disappearing.
func newRuntimeProcessingJobWorker(
	store documents.IngestionJobQueue,
	assets acceptedAssetProcessor,
	identityID string,
	workerID string,
	leaseDuration time.Duration,
) *documents.IngestionJobWorker {
	handlers := map[string]documents.IngestionJobHandler{
		assetProcessJobType: runtimeAssetProcessHandler{assets: assets},
	}
	worker := &documents.IngestionJobWorker{
		Store:         store,
		IdentityID:    identityID,
		JobType:       assetProcessJobType,
		WorkerID:      workerID,
		LeaseDuration: leaseDuration,
		BatchSize:     1,
		RetryBackoff:  time.Minute,
		Handlers:      handlers,
	}
	if depthSource, ok := store.(documents.IngestionQueueDepthSource); ok {
		worker.QueueDepth = depthSource
	}
	return worker
}

func (p *runtimeTenantIngestionProcessor) ProcessOnce(ctx context.Context) (int, error) {
	if p == nil || p.identities == nil || p.worker == nil {
		return 0, fmt.Errorf("tenant ingestion processor is not configured")
	}
	warm, sweep := p.heat.due()
	if !sweep {
		return p.processIdentities(ctx, warm)
	}
	identities, err := p.identities.ListIdentities(ctx)
	if err != nil {
		return 0, err
	}
	active := make([]identity.Identity, 0, len(identities))
	ids := make([]string, 0, len(identities))
	for _, candidate := range identities {
		if !candidate.Deactivated && candidate.ID != "" {
			active = append(active, candidate)
			ids = append(ids, candidate.ID)
		}
	}
	p.pruneRetainedWorkers(active)
	p.heat.swept(active)
	return p.processIdentities(ctx, ids)
}

// processIdentities runs width rounds over ids on width workers, and keeps warm for the next pass
// each identity that had work.
func (p *runtimeTenantIngestionProcessor) processIdentities(ctx context.Context, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	width := p.width
	if width <= 0 {
		width = 1
	}
	workerIDPrefix := p.workerIDPrefix
	if workerIDPrefix == "" {
		workerIDPrefix = runtimeIngestionWorkerID
	}
	tasks := make(chan string)
	type outcome struct {
		count int
		err   error
	}
	outcomes := make(chan outcome, width)
	var workers sync.WaitGroup
	for slot := 0; slot < width; slot++ {
		workerID := fmt.Sprintf("%s-%d", workerIDPrefix, slot+1)
		workers.Go(func() {
			count := 0
			var errs []error
			for identityID := range tasks {
				processed, processErr := p.processorFor(identityID, workerID).ProcessOnce(ctx)
				count += processed
				if processed > 0 {
					p.heat.worked(identityID)
				}
				if processErr != nil {
					errs = append(errs, fmt.Errorf("identity %s: %w", identityID, processErr))
				}
			}
			outcomes <- outcome{count: count, err: errors.Join(errs...)}
		})
	}
	for round := 0; round < width; round++ {
		for _, identityID := range ids {
			tasks <- identityID
		}
	}
	close(tasks)
	workers.Wait()
	close(outcomes)
	processed := 0
	var errs []error
	for result := range outcomes {
		processed += result.count
		if result.err != nil {
			errs = append(errs, result.err)
		}
	}
	return processed, errors.Join(errs...)
}

func newRuntimeIngestionWorker(name string, processor runtimeIngestionProcessor, interval time.Duration) *runtimeIngestionWorker {
	return &runtimeIngestionWorker{
		name:      name,
		processor: processor,
		interval:  interval,
		stop:      make(chan struct{}),
	}
}

func (w *runtimeIngestionWorker) Start(ctx context.Context) {
	if w == nil || w.processor == nil || w.interval <= 0 {
		return
	}
	w.wg.Go(func() {
		if w.interruptible {
			interrupted, cancel := context.WithCancel(ctx)
			defer cancel()
			w.wg.Go(func() {
				select {
				case <-w.stop:
					cancel()
				case <-interrupted.Done():
				}
			})
			ctx = interrupted
		}
		ticker := time.NewTicker(w.interval)
		defer ticker.Stop()
		w.processOnce(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-w.stop:
				return
			case <-ticker.C:
				w.processOnce(ctx)
			}
		}
	})
}

func (w *runtimeIngestionWorker) Stop() {
	if w == nil {
		return
	}
	w.once.Do(func() { close(w.stop) })
	done := make(chan struct{})
	go func() {
		w.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(runtimeIngestionWorkerStopTimeout):
	}
}

func (w *runtimeIngestionWorker) processOnce(ctx context.Context) {
	if _, err := w.processor.ProcessOnce(ctx); err != nil {
		slog.Warn("aura serve: "+w.name, "err", err)
	}
}
