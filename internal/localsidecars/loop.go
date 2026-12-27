package localsidecars

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"
)

const (
	// interval is how soon a sidecar that `docker compose up -d` started again is stopped once it
	// has settled.
	interval = 60 * time.Second
	// settleInterval follows a container until it is ready (starting or unhealthy), so the
	// cockpit sees the change within seconds instead of a minute.
	settleInterval = 5 * time.Second
	// callTimeout bounds one sidecar's Docker calls: a stop waits up to the container's own
	// stop timeout, 10 s by default.
	callTimeout = 30 * time.Second
)

// The states GET /api/admin/sidecars reports.
const (
	StateRunning     = "running"
	StateStopped     = "stopped"
	StateStarting    = "starting"
	StateMissing     = "missing"
	StateUnknown     = "unknown"
	StateStartFailed = "start_failed"
)

// The health values, Docker's own. A container that is not running has none: Docker keeps the
// last health of an exited container (measured 2026-12-04), which no longer says anything.
const (
	HealthHealthy   = "healthy"
	HealthStarting  = "starting"
	HealthUnhealthy = "unhealthy"
	HealthNone      = "none"
)

// Observed is what the Docker daemon says about one container.
type Observed struct {
	Exists, Running bool
	Health          string
}

// Engine is the Docker daemon, reduced to the three calls the loop makes.
type Engine interface {
	Observe(ctx context.Context, name string) (Observed, error)
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
}

// Status is one sidecar as the cockpit shows it.
type Status struct {
	Name    string
	Backend Backend
	Wanted  bool
	State   string
	Health  string
}

// WantedFunc says, at each tick, which backends route to their local sidecar.
type WantedFunc func(ctx context.Context) map[Backend]bool

// Loop reconciles each sidecar's container with its backend's route, read again at every tick.
type Loop struct {
	engine   Engine
	wanted   WantedFunc
	sidecars []Sidecar
	// started and logged belong to the goroutine that ticks.
	started map[string]bool
	logged  map[string]string
	wake    chan struct{}

	mu     sync.Mutex
	status []Status
}

// NewLoop builds the loop over engine. Until its first tick every sidecar is unknown.
func NewLoop(engine Engine, wanted WantedFunc, sidecars []Sidecar) *Loop {
	l := &Loop{engine: engine, wanted: wanted, sidecars: sidecars, started: map[string]bool{}, logged: map[string]string{}, wake: make(chan struct{}, 1)}
	for _, sc := range sidecars {
		l.status = append(l.status, Status{Name: sc.Name, Backend: sc.Backend, State: StateUnknown, Health: HealthNone})
	}
	return l
}

// Run ticks at once, then every interval, until ctx ends. It never blocks the caller's boot
// when run in its own goroutine.
func (l *Loop) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			timer.Reset(l.tick(ctx))
		case <-l.wake:
			timer.Reset(l.tick(ctx))
		}
	}
}

// Nudge makes the loop tick now, for a change a person is waiting on. A nil loop has nothing to do.
func (l *Loop) Nudge() {
	if l == nil {
		return
	}
	select {
	case l.wake <- struct{}{}:
	default: // a tick is already due
	}
}

// Snapshot is the status of every sidecar as of the last tick; a nil loop has none.
func (l *Loop) Snapshot() []Status {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.status)
}

// tick reconciles every sidecar once and says when to tick next.
func (l *Loop) tick(ctx context.Context) time.Duration {
	next := interval
	wantedCtx, cancel := context.WithTimeout(ctx, callTimeout)
	wanted := l.wanted(wantedCtx)
	cancel()
	status := make([]Status, 0, len(l.sidecars))
	for i, sc := range l.sidecars {
		callCtx, cancel := context.WithTimeout(ctx, callTimeout)
		// l.status is written only by this goroutine, so it is read here without the lock.
		st, action, err := l.reconcile(callCtx, sc, wanted[sc.Backend], l.status[i], ready(status, sc.After))
		cancel()
		l.log(st, action, err)
		if st.State == StateStarting || st.Health == HealthUnhealthy {
			next = settleInterval
		}
		status = append(status, st)
	}
	l.mu.Lock()
	l.status = status
	l.mu.Unlock()
	return next
}

// The actions reconcile takes, as the log names them.
const (
	actionStop  = "stop"
	actionStart = "start"
)

// reconcile stops an unwanted running container and starts a wanted stopped one, at most once
// per process and route: a sidecar that cannot start is reported, never cycled, and a change of
// route or a restart of Aura tries again. A daemon that does not answer changes nothing. prev is
// the sidecar's status at the last tick, and ready whether the one it starts after is. It returns
// the action it took.
func (l *Loop) reconcile(ctx context.Context, sc Sidecar, wanted bool, prev Status, ready bool) (Status, string, error) {
	st := Status{Name: sc.Name, Backend: sc.Backend, Wanted: wanted, State: StateUnknown, Health: HealthNone}
	if wanted != prev.Wanted {
		delete(l.started, sc.Name)
	}
	obs, err := l.engine.Observe(ctx, sc.Name)
	switch {
	case err != nil:
		return st, "", err
	case !obs.Exists:
		st.State = StateMissing
		return st, "", nil
	case obs.Running && st.Wanted:
		return running(st, obs), "", nil
	case obs.Running && (obs.Health == HealthStarting || prev.Health == HealthStarting):
		// `compose up -d --wait` (scripts/install.sh) fails when a container it waits on exits
		// before it is healthy (measured 2026-12-04). A starting container is left to finish and
		// stopped one settle tick after it settles, once Compose has seen it.
		st.State, st.Health = StateStarting, obs.Health
		return st, "", nil
	case obs.Running:
		if err := l.engine.Stop(ctx, sc.Name); err != nil {
			return running(st, obs), actionStop, err
		}
		st.State = StateStopped
		return st, actionStop, nil
	case !st.Wanted || !ready:
		st.State = StateStopped
		return st, "", nil
	case l.started[sc.Name]:
		// A container that ran after the start and was then stopped did start.
		st.State = StateStartFailed
		if prev.State == StateRunning || prev.State == StateStopped {
			st.State = StateStopped
		}
		return st, "", nil
	}
	l.started[sc.Name] = true
	if err := l.engine.Start(ctx, sc.Name); err != nil {
		st.State = StateStartFailed
		return st, actionStart, err
	}
	st.State = StateStarting
	return st, actionStart, nil
}

// ready reports whether the sidecar named after runs and is not unhealthy or starting, by this
// tick's own statuses; an empty name is always ready.
func ready(status []Status, after string) bool {
	return after == "" || slices.ContainsFunc(status, func(st Status) bool {
		return st.Name == after && st.State == StateRunning && st.Health != HealthUnhealthy
	})
}

// running reports a running container with its health. An unhealthy one stays running: a first
// STT boot on a slow line downloads its model past the start period and turns healthy later.
func running(st Status, obs Observed) Status {
	st.State, st.Health = StateRunning, obs.Health
	if obs.Health == HealthStarting {
		st.State = StateStarting
	}
	return st
}

// log records a sidecar when its state changes and every time the loop stops or starts it, so a
// `compose up -d` undone between two ticks still leaves a line. A state that holds, and a
// failure that repeats every tick, are logged once.
func (l *Loop) log(st Status, action string, err error) {
	acted := action != "" && err == nil
	if !acted && l.logged[st.Name] == st.State {
		return
	}
	l.logged[st.Name] = st.State
	attrs := []any{"state", st.State, "wanted", st.Wanted, "health", st.Health}
	if action != "" {
		attrs = append(attrs, "action", action)
	}
	if err != nil {
		slog.Warn("localsidecars: "+st.Name, append(attrs, "err", err)...)
		return
	}
	slog.Info("localsidecars: "+st.Name, attrs...)
}
