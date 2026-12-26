package usersandbox

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// browserCloseGrace is how long after agent-browser's own idle close the router looks for its
// Chrome, so a Chrome closing on time is found closed.
const browserCloseGrace = 30 * time.Second

// browserStopTimeout bounds one look into a box and its stop.
const browserStopTimeout = time.Minute

// browserWatch is one browser box's stop timer and the last use it was armed from.
type browserWatch struct {
	timer *time.Timer
	used  time.Time
}

// TouchBrowser records a browser tool call on identityID's box, which pushes its stop back. A
// box the router does not hold, because it was stopped or never routed, stays as it is: the
// next route resumes and watches it.
func (r *SandboxRouter) TouchBrowser(identityID string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if watch, ok := r.browserWatch[identityID]; ok {
		watch.used = r.clock()
	}
}

// watchBrowser arms, or rearms, identityID's stop timer from now. Called with r.mu held.
func (r *SandboxRouter) watchBrowser(identityID string) {
	now := r.clock()
	if watch, ok := r.browserWatch[identityID]; ok {
		watch.used = now
		return
	}
	watch := &browserWatch{used: now}
	watch.timer = time.AfterFunc(r.browserIdle(), func() { r.closeIdleBrowser(identityID) })
	r.browserWatch[identityID] = watch
}

// forgetBrowser stops identityID's stop timer and drops it. Called with r.mu held.
func (r *SandboxRouter) forgetBrowser(identityID string) {
	if watch, ok := r.browserWatch[identityID]; ok {
		watch.timer.Stop()
		delete(r.browserWatch, identityID)
	}
}

func (r *SandboxRouter) browserIdle() time.Duration {
	if r.browserIdleAfter > 0 {
		return r.browserIdleAfter
	}
	return browserIdleClose + browserCloseGrace
}

// closeIdleBrowser stops identityID's browser box once it has had no call for browserIdle and its
// Chrome is closed. A box still in use, or whose Chrome is open, waits another period; one whose
// look or stop fails is left running and forgotten, so its next route watches it again. A box
// the router no longer holds, as after its identity's teardown, is forgotten.
func (r *SandboxRouter) closeIdleBrowser(identityID string) {
	defer r.identities.Lock(identityID)()
	r.mu.Lock()
	watch, ok := r.browserWatch[identityID]
	h, held := r.handles[trackingKey(identityID, Browser)]
	if ok && !held {
		r.forgetBrowser(identityID)
	}
	if !ok || !held {
		r.mu.Unlock()
		return
	}
	if left := r.browserIdle() - r.clock().Sub(watch.used); left > 0 {
		watch.timer.Reset(left)
		r.mu.Unlock()
		return
	}
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), browserStopTimeout)
	defer cancel()
	open, err := r.chromeOpen(ctx, h)
	if err == nil && open {
		r.mu.Lock()
		watch.timer.Reset(r.browserIdle())
		r.mu.Unlock()
		return
	}
	if err == nil {
		err = r.backend.Suspend(ctx, h)
	}
	r.mu.Lock()
	r.forgetBrowser(identityID)
	if err == nil {
		delete(r.handles, trackingKey(identityID, Browser))
	}
	r.mu.Unlock()
	if err != nil {
		slog.Warn("sandbox: a browser box was left running", "identity", identityID, "err", err)
		return
	}
	slog.Info("sandbox: browser box stopped after its Chrome closed", "identity", identityID)
}

func (r *SandboxRouter) chromeOpen(ctx context.Context, h BoxHandle) (bool, error) {
	res, err := r.backend.Exec(ctx, h, ExecRequest{Command: chromeProbe})
	if err != nil {
		return false, fmt.Errorf("look for its Chrome: %w", err)
	}
	return res.ExitCode == 0, nil
}

// WatchBrowserBoxes watches every running browser box, as at boot, so the boxes a previous
// process left up stop once their Chrome is closed. It starts none. A backend that cannot list
// browser boxes has none to watch.
func (r *SandboxRouter) WatchBrowserBoxes(ctx context.Context) (int, error) {
	if r == nil || r.backend == nil {
		return 0, errBackendUnavailable
	}
	inventory, ok := backendAs[interface {
		RunningBrowserBoxes(context.Context) ([]BoxHandle, error)
	}](r)
	if !ok {
		return 0, nil
	}
	boxes, err := inventory.RunningBrowserBoxes(ctx)
	if err != nil {
		return 0, fmt.Errorf("list browser boxes: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, h := range boxes {
		key := trackingKey(h.IdentityID, Browser)
		if _, held := r.handles[key]; !held {
			r.handles[key] = h
		}
		r.watchBrowser(h.IdentityID)
	}
	return len(boxes), nil
}
