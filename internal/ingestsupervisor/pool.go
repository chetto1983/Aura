package ingestsupervisor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"time"
)

// retryTicks is how many poll intervals a failed run waits before its identity runs again
// with nothing new; a change or a new spec runs it at once.
const retryTicks = 4

// stopTimeout bounds stopping a run, so a child that will not die cannot hold the loop.
const stopTimeout = 15 * time.Second

// identityState is what the pool knows of one desired identity between its runs.
type identityState struct {
	spec ProcessSpec
	// latest is the highest change seq last read; covered the one the last good run covered.
	latest, covered int64
	// goodFingerprint is the spec the last good run ran with, zero before one.
	goodFingerprint [sha256.Size]byte
	lastGood        time.Time
	// failedAt, failedPosition and failedFingerprint are the last failed run's, zero after a
	// good one: during the backoff only what is past them runs the identity again.
	failedAt          time.Time
	failedPosition    int64
	failedFingerprint [sha256.Size]byte
	// woken records a notification since the last launch, running or not.
	woken bool
	// waitingSince orders the due identities: the one waiting longest runs first.
	waitingSince time.Time
	run          *run
}

// run is one launched catch-up: the position it covers, read before its launch, so a change
// committed while it lists the bucket is past it and the next run applies it.
type run struct {
	process     Process
	position    int64
	fingerprint [sha256.Size]byte
	started     time.Time
	stopping    bool
}

type runResult struct {
	identityID string
	run        *run
	err        error
}

func (s *Supervisor) wake(identityID string) {
	if state := s.identities[identityID]; state != nil {
		state.woken = true
	}
}

// due says whether an identity has work: it has not run yet, its spec changed, a change was
// recorded or notified past what its last good run covered, or its full pass is due. After a
// failed run it waits retryTicks unless a change or a spec is newer than that run's: a file that
// always fails must not hold the identity's next uploads, nor turn every tick into a run.
func (s *Supervisor) due(state *identityState, now time.Time) bool {
	if state.run != nil {
		return false
	}
	if !state.failedAt.IsZero() && now.Before(state.failedAt.Add(retryTicks*s.options.PollInterval)) {
		return state.woken || state.latest > state.failedPosition ||
			state.spec.fingerprint() != state.failedFingerprint
	}
	return state.lastGood.IsZero() ||
		state.goodFingerprint != state.spec.fingerprint() ||
		state.woken || state.latest > state.covered ||
		now.Sub(state.lastGood) >= s.options.FullPass
}

// dispatch launches the due identities, the longest waiting first, while a worker is free.
// Before any route has resolved there is nothing to launch.
func (s *Supervisor) dispatch(ctx context.Context) {
	if !s.routed || ctx.Err() != nil {
		return
	}
	now := s.now()
	var due []string
	for identityID, state := range s.identities {
		if s.due(state, now) {
			due = append(due, identityID)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		a, b := s.identities[due[i]], s.identities[due[j]]
		if !a.waitingSince.Equal(b.waitingSince) {
			return a.waitingSince.Before(b.waitingSince)
		}
		return due[i] < due[j]
	})
	for _, identityID := range due {
		if s.running >= s.options.Workers {
			return
		}
		s.launch(ctx, identityID, s.identities[identityID])
	}
}

func (s *Supervisor) launch(ctx context.Context, identityID string, state *identityState) {
	// Read now, not at the last tick: the run covers the rows committed before it starts.
	position, ok := s.readPosition(ctx, identityID)
	if !ok {
		return
	}
	fingerprint := state.spec.fingerprint()
	state.woken, state.latest = false, max(state.latest, position)
	process, err := s.launcher.Start(ctx, state.spec)
	if err != nil {
		state.failed(s.now(), position, fingerprint)
		s.options.Logger.Warn("identity ingest did not start", "identity", identityID, "error", err)
		return
	}
	started := &run{process: process, position: position, fingerprint: fingerprint, started: s.now()}
	state.run = started
	s.running++
	go func() {
		s.results <- runResult{identityID: identityID, run: started, err: <-process.Done()}
	}()
}

// finish records a run's result. A good run moves the identity's position to the one read
// before its launch; a failed one moves nothing and holds the identity for retryTicks.
func (s *Supervisor) finish(result runResult) {
	s.running--
	state := s.identities[result.identityID]
	if state == nil || state.run != result.run {
		return
	}
	state.run = nil
	now := s.now()
	state.waitingSince = now
	if result.run.stopping {
		return
	}
	elapsed := now.Sub(result.run.started).Round(time.Millisecond)
	if result.err != nil {
		state.failed(now, result.run.position, result.run.fingerprint)
		s.options.Logger.Warn("identity ingest run failed", "identity", result.identityID,
			"elapsed", elapsed.String(), "error", result.err)
		return
	}
	state.covered = max(state.covered, result.run.position)
	state.goodFingerprint, state.lastGood = result.run.fingerprint, now
	state.failed(time.Time{}, 0, [sha256.Size]byte{})
	s.options.Logger.Info("identity ingest ran", "identity", result.identityID,
		"elapsed", elapsed.String(), "position", result.run.position)
}

func (state *identityState) failed(at time.Time, position int64, fingerprint [sha256.Size]byte) {
	state.failedAt, state.failedPosition, state.failedFingerprint = at, position, fingerprint
}

// forgetUndesired drops the identities no longer desired and stops their runs.
func (s *Supervisor) forgetUndesired(ctx context.Context, desired map[string]ProcessSpec) error {
	var stopErr error
	for identityID, state := range s.identities {
		if _, wanted := desired[identityID]; wanted {
			continue
		}
		if state.run != nil {
			stopErr = errors.Join(stopErr, s.stop(ctx, identityID, state.run))
		}
		delete(s.identities, identityID)
		delete(s.positionErr, identityID)
	}
	return stopErr
}

func (s *Supervisor) stop(ctx context.Context, identityID string, running *run) error {
	running.stopping = true
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer cancel()
	if err := running.process.Stop(ctx); err != nil {
		return fmt.Errorf("stop ingest for %s: %w", identityID, err)
	}
	return nil
}

// stopAll stops every run still going; their results land in the buffered results channel.
func (s *Supervisor) stopAll(ctx context.Context) error {
	var stopErr error
	for identityID, state := range s.identities {
		if state.run != nil {
			stopErr = errors.Join(stopErr, s.stop(ctx, identityID, state.run))
		}
	}
	return stopErr
}
