// serve_steer.go wires the D-07/D-08 steer queue TTL sweep into the
// daemon composition root. Mirrors approval_expiry.go's shape exactly: one
// conversations.Sweeper, started on the resident work ctx alongside every other
// background loop in runServe (including plan 51-01's delegation claim loop), stopped
// in drainShutdown. No second scheduler — the interval-driven tick primitive is the
// SAME one every other periodic worker in this daemon already uses.
package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/steer"
)

// steerQueueSweepBatchSize bounds one sweep tick's ExpireDue call, mirroring
// approvalExpiryBatchSize's own reasoning: a batch cap keeps one tick bounded even if a
// long daemon outage let due rows pile up, deferring the remainder to the next tick
// rather than blocking the sweep loop on an unbounded pass.
const steerQueueSweepBatchSize = 100

// newSteerQueueSweeper builds the resident TTL sweep over aura.steer_queue. sweeper is
// nil-safe (steer.Sweeper's own ExpireDue guards against a nil/unconfigured receiver),
// matching newRuntimeDelegationWorker's own "no pool configured degrades to a no-op"
// posture rather than the caller needing its own nil check.
//
// A TTL of <=0 (expiry disabled) makes the interval 0, conversations.Sweeper.Start's own "no worker
// launched" state: a queue where nothing ever expires needs no sweep.
func newSteerQueueSweeper(sweeper *steer.Sweeper, ttl time.Duration) *conversations.Sweeper {
	return conversations.NewSweeper(conversations.SweeperConfig{
		Interval: approvalExpiryInterval(ttl),
		Sweep: func(ctx context.Context) {
			expired, err := sweeper.ExpireDue(ctx, time.Now(), steerQueueSweepBatchSize)
			if err != nil {
				slog.Warn("aura serve: steer queue TTL sweep", "err", err)
				return
			}
			if expired > 0 {
				slog.Info("aura serve: expired steer queue rows", "count", expired)
			}
		},
	})
}
