package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/redact"
)

// mcp_live_mount_retry.go mounts late a server that failed to mount at start: until 2026-12-04
// one was logged once and stayed unmounted until Aura restarted. The schedule is Hermes's
// park-and-probe for a server down at start, on fixed steps
// (docs/superpowers/specs/2026-12-04-self-healing-on-compose-design.md §3). A server that
// mounted and then lost its session is the bridge supervisor's to redial, not this loop's.

// The two short first steps are for a module just switched on: its sidecar answers in about a second
// (measured 2026-12-27), and a first step of 30 s was the whole wait.
var lateMountSchedule = [...]time.Duration{
	5 * time.Second, 10 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 30 * time.Minute,
}

const lateMountSteadyDelay = time.Hour

// lateMountDelay is the wait before late attempt n, counted from 0.
func lateMountDelay(attempt int) time.Duration {
	if attempt >= 0 && attempt < len(lateMountSchedule) {
		return lateMountSchedule[attempt]
	}
	return lateMountSteadyDelay
}

type onMountFailedContextKey struct{}

// withOnMountFailed makes the boot loop hand each server it could not mount to onMountFailed.
// Only serve sets it, so that its live mounter can mount them late.
func withOnMountFailed(ctx context.Context, onMountFailed func(name string)) context.Context {
	return context.WithValue(ctx, onMountFailedContextKey{}, onMountFailed)
}

func onMountFailedFrom(ctx context.Context) func(name string) {
	onMountFailed, _ := ctx.Value(onMountFailedContextKey{}).(func(name string))
	return onMountFailed
}

// The late mount ends on any of these; every other failure waits for the next step.
var (
	errLateMountOwned    = errors.New("mcp server is already mounted")
	errLateMountDisabled = errors.New("mcp server is no longer enabled")
	errLateMountNoOwner  = errors.New("mcp server has no grant owner")
)

func lateMountEnds(err error) bool {
	return errors.Is(err, errLateMountOwned) || errors.Is(err, errLateMountDisabled) ||
		errors.Is(err, errLateMountNoOwner) || errors.Is(err, errLiveMountClosed)
}

// scheduleLateMount runs retryLate for name in its own goroutine, which Close joins.
func (m *liveMCPMount) scheduleLateMount(ctx context.Context, name string) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		m.retryLate(ctx, name)
	}()
}

// mountSoon is scheduleLateMount for a server whose sidecar has just been told to start. A loop
// already trying it may be an hour from its next step: it starts over instead.
func (m *liveMCPMount) mountSoon(ctx context.Context, name string) {
	m.mu.Lock()
	wake := m.lateWakes[name]
	_, trying := m.retrying[name]
	if trying {
		m.retrying[name] = true // for a loop inside an attempt, which has no sleep to end yet
	}
	m.mu.Unlock()
	switch {
	case wake != nil:
		wake()
	case !trying:
		m.scheduleLateMount(ctx, name)
	}
}

// sleepLate waits d, less when mountSoon asks: during the wait, or during the attempt before it.
func (m *liveMCPMount) sleepLate(name string, d time.Duration) error {
	ctx, wake := context.WithCancel(m.lateCtx)
	defer wake()
	m.mu.Lock()
	asked := m.retrying[name]
	m.retrying[name] = false
	m.lateWakes[name] = wake
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.lateWakes, name)
		m.mu.Unlock()
	}()
	if asked {
		return context.Canceled
	}
	return m.sleep(ctx, d)
}

// retryLate tries to mount name on lateMountDelay's schedule until it mounts or nothing is left
// to wait for: the mounter closed, the server left the runtime set, no identity owns its grant
// any more (OnAuthorized mounts it when one does), or another mount took it. Each attempt reads
// the server's configuration afresh, so an operator's edit is what mounts. One loop runs per
// server; a second call for the same name returns at once.
func (m *liveMCPMount) retryLate(ctx context.Context, name string) {
	if !m.claimLateMount(name) {
		return
	}
	defer func() {
		if m.releaseLateMount(name) {
			m.scheduleLateMount(ctx, name)
		}
	}()
	// The caller's values stay, the identity among them; lateCtx alone ends the loop.
	ctx = context.WithoutCancel(ctx)
	slog.Info("mcp late mount: retrying on a schedule", "server", redact.Line(name), "first_in", lateMountDelay(0).String())
	for attempt := 0; ; attempt++ {
		if m.sleepLate(name, lateMountDelay(attempt)) != nil {
			if m.lateCtx.Err() != nil {
				return
			}
			attempt = -1 // woken by mountSoon: the schedule starts over
			continue
		}
		err := m.lateMountAttempt(ctx, name)
		if err == nil {
			m.reconnects.Count(ctx, name, mcptools.ReconnectLateMounted)
			return
		}
		if lateMountEnds(err) {
			return
		}
	}
}

// lateMountAttempt makes one attempt. Close cancels all of it, the registry reads and the owner
// lookup included, so a hung Postgres never holds Close. The mount runs under the server's lock,
// so an operator's mount that landed first is seen and no second session is opened beside it;
// it is a single handshake bounded as an operator's is, because the schedule is the retry.
func (m *liveMCPMount) lateMountAttempt(ctx context.Context, name string) error {
	attemptCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(m.lateCtx, cancel)()

	server, err := m.lateMountTarget(attemptCtx, name)
	if err != nil {
		return err
	}
	ownerCtx, err := m.ownerContext(attemptCtx, name, server)
	if err != nil {
		m.warnUnlessClosed("mcp late mount: could not resolve the grant owner; trying at the next step",
			"server", redact.Line(name), "err", err)
		return err
	}
	if deferredOAuthMount(server) && identityctx.IdentityID(ownerCtx) == "" {
		slog.Warn("mcp late mount: no grant owner resolved; stopping until an authorization mounts it",
			"server", redact.Line(name))
		return errLateMountNoOwner
	}

	lock := m.serverLock(name)
	lock.Lock()
	defer lock.Unlock()
	m.mu.Lock()
	_, owned := m.closers[name]
	m.mu.Unlock()
	if owned {
		return errLateMountOwned
	}
	// A disable writes the registry, then unmounts under this lock. One that landed after the
	// read above found nothing to unmount, so the registry is read again here.
	if server, err = m.lateMountTarget(attemptCtx, name); err != nil {
		return err
	}
	return m.mountHeld(ownerCtx, name, server, mcptools.MountRetryPolicy{Attempts: 1}, requestMountTimeout)
}

// lateMountTarget reads name's configuration afresh, so an operator's edit is what mounts.
func (m *liveMCPMount) lateMountTarget(ctx context.Context, name string) (mcp.ManagedServer, error) {
	_, policies, err := mcpRuntimeSetContext(ctx)
	if err != nil {
		m.warnUnlessClosed("mcp late mount: could not read the MCP registry; trying at the next step",
			"server", redact.Line(name), "err", err)
		return mcp.ManagedServer{}, err
	}
	server, runnable := policies[name]
	if !runnable {
		slog.Info("mcp late mount: the server is no longer enabled; stopping", "server", redact.Line(name))
		return mcp.ManagedServer{}, errLateMountDisabled
	}
	return server, nil
}

// warnUnlessClosed logs a failed attempt, unless Close cancelled it: the loop is ending then,
// and the cancellation is not a fault.
func (m *liveMCPMount) warnUnlessClosed(msg string, args ...any) {
	if m.lateCtx.Err() == nil {
		slog.Warn(msg, args...)
	}
}

func (m *liveMCPMount) claimLateMount(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, running := m.retrying[name]; running || m.closed {
		return false
	}
	m.retrying[name] = false
	return true
}

// releaseLateMount reports whether mountSoon asked again while the last attempt ran.
func (m *liveMCPMount) releaseLateMount(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	again := m.retrying[name]
	delete(m.retrying, name)
	return again
}

// sleepContext waits d, or returns ctx's error as soon as ctx ends.
func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
