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

// identityState is what the pool knows of one desired identity between its runs. covered,
// lastFull and goodFingerprint outlive a restart in position.json (position.go).
type identityState struct {
	spec ProcessSpec
	// latest is the highest change seq last read; covered the one the last good run covered.
	latest, covered int64
	// goodFingerprint is the spec the last good run ran with, zero before one.
	goodFingerprint [sha256.Size]byte
	// lastFull is when the last good full pass started, zero before one. Only a good full pass
	// vouches for the rows up to covered, so a changes run needs one first.
	lastFull time.Time
	// needFull follows a failed changes run: its rows are for a full pass to find again.
	needFull bool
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

// run is one launched run: the position it covers, read before its launch, so a change
// committed while it lists the bucket is past it and the next run applies it.
type run struct {
	process     Process
	position    int64
	fingerprint [sha256.Size]byte
	started     time.Time
	changes     bool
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

// due says whether an identity has work: a full pass is due, or a change was recorded or
// notified past what its last good run covered. After a failed run it waits retryTicks unless
// a change or a spec is newer than that run's: a file that always fails must not hold the
// identity's next uploads, nor turn every tick into a run.
func (s *Supervisor) due(state *identityState, now time.Time) bool {
	if state.run != nil {
		return false
	}
	if !state.failedAt.IsZero() && now.Before(state.failedAt.Add(retryTicks*s.options.PollInterval)) {
		return state.woken || state.latest > state.failedPosition ||
			state.spec.fingerprint() != state.failedFingerprint
	}
	return s.fullDue(state, now) || state.woken || state.latest > state.covered
}

// fullDue says whether the identity's next run lists its whole bucket: it never had a good
// full pass, its spec changed since its last good run, its last changes run failed, or its
// full pass interval is over.
func (s *Supervisor) fullDue(state *identityState, now time.Time) bool {
	return state.lastFull.IsZero() || state.needFull ||
		state.goodFingerprint != state.spec.fingerprint() ||
		now.Sub(state.lastFull) >= s.options.FullPass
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
	fingerprint, spec := state.spec.fingerprint(), state.spec
	state.woken, state.latest = false, max(state.latest, position)
	changes := !s.fullDue(state, s.now())
	if changes {
		if position <= state.covered {
			return // a notification its last run already covered
		}
		spec.Changes = &ChangeRange{After: state.covered, Until: position}
	}
	process, err := s.launcher.Start(ctx, spec)
	if err != nil {
		state.failed(s.now(), position, fingerprint)
		s.options.Logger.Warn("identity ingest did not start", "identity", identityID, "error", err)
		return
	}
	started := &run{process: process, position: position, fingerprint: fingerprint, started: s.now(), changes: changes}
	state.run = started
	s.running++
	go func() {
		s.results <- runResult{identityID: identityID, run: started, err: <-process.Done()}
	}()
}

// finish records a run's result. A good run moves the identity's position to the one read
// before its launch and saves it, and so does one with document errors; a failed one moves
// nothing and holds the identity for retryTicks, and after a failed changes run the next run is
// a full pass.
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
	kind := runKind(result.run)
	if result.err != nil && !errors.Is(result.err, ErrDocumentErrors) {
		state.failed(now, result.run.position, result.run.fingerprint)
		state.needFull = state.needFull || result.run.changes
		s.options.Logger.Warn("identity ingest run failed", "identity", result.identityID, "run", kind,
			"elapsed", elapsed.String(), "error", result.err)
		return
	}
	state.covered = max(state.covered, result.run.position)
	state.goodFingerprint = result.run.fingerprint
	if !result.run.changes {
		// A full pass vouches for exactly what it read: after a database restored from an
		// older backup, the position comes down to the sequence that exists.
		state.covered = result.run.position
		state.lastFull, state.needFull = result.run.started, false
	}
	state.failed(time.Time{}, 0, [sha256.Size]byte{})
	s.savePosition(result.identityID, state)
	if result.err != nil {
		s.options.Logger.Warn("identity ingest ran; some objects failed to index", "identity", result.identityID,
			"run", kind, "elapsed", elapsed.String(), "position", result.run.position)
		return
	}
	s.options.Logger.Info("identity ingest ran", "identity", result.identityID, "run", kind,
		"elapsed", elapsed.String(), "position", result.run.position)
}

func runKind(r *run) string {
	if r.changes {
		return "changes"
	}
	return "full"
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
