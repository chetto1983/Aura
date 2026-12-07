// Package stackhealth exports the health and the last start time of every container in Aura's
// own Compose project. It only reads Docker: the restarts are docker-autoheal's.
package stackhealth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chetto1983/aura/internal/dockerfind"
	"github.com/chetto1983/aura/internal/obs"
	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const (
	meterName       = "github.com/chetto1983/aura/internal/stackhealth"
	defaultInterval = 30 * time.Second
	sampleTimeout   = 10 * time.Second
	auraContainer   = "aura"
	projectLabel    = "com.docker.compose.project"
	serviceLabel    = "com.docker.compose.service"
	// A `docker compose run` container carries its service's label; it is not that service.
	oneOffLabel = "com.docker.compose.oneoff"
)

const (
	stateHealthy   = "healthy"
	stateUnhealthy = "unhealthy"
	stateStarting  = "starting"
	stateNone      = "none"
	stateStopped   = "stopped"
)

// Docker is the read-only part of the Engine API the observer calls.
type Docker interface {
	dockerfind.Lister
	ContainerInspect(ctx context.Context, id string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error)
}

// Config wires an Observer. A zero Interval means 30 s; a nil Logger means slog.Default().
type Config struct {
	Docker   Docker
	Interval time.Duration
	Logger   *slog.Logger
}

type observation struct {
	state     string
	startedAt int64 // Unix seconds; 0 when Docker reports no start
}

// Observer samples the stack on a ticker and serves the last whole sample to the metric
// callback. A failed sample clears it: no series is better than a stale one.
type Observer struct {
	docker       Docker
	interval     time.Duration
	logger       *slog.Logger
	health       metric.Int64ObservableGauge
	started      metric.Int64ObservableGauge
	registration metric.Registration
	current      atomic.Pointer[map[string]observation]

	sampleMu sync.Mutex
	failing  bool

	lifecycleMu sync.Mutex
	cancel      context.CancelFunc
	done        chan struct{}
	closed      bool
}

// NewObserver registers the catalog gauges against the process-global meter provider.
func NewObserver(cfg Config) (*Observer, error) {
	return newObserver(otel.Meter(meterName), cfg)
}

func newObserver(meter metric.Meter, cfg Config) (*Observer, error) {
	if cfg.Docker == nil {
		return nil, errors.New("stack health observer needs a Docker client")
	}
	if cfg.Interval < 0 {
		return nil, errors.New("stack health observer interval must not be negative")
	}
	if cfg.Interval == 0 {
		cfg.Interval = defaultInterval
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	health, err := int64Gauge(meter, obs.ContainerHealthID)
	if err != nil {
		return nil, err
	}
	started, err := int64Gauge(meter, obs.ContainerStartedAtID)
	if err != nil {
		return nil, err
	}
	o := &Observer{docker: cfg.Docker, interval: cfg.Interval, logger: cfg.Logger, health: health, started: started}
	o.registration, err = meter.RegisterCallback(o.observe, health, started)
	if err != nil {
		return nil, fmt.Errorf("register stack health callback: %w", err)
	}
	return o, nil
}

func int64Gauge(meter metric.Meter, id obs.InstrumentID) (metric.Int64ObservableGauge, error) {
	descriptor := obs.MustDescriptor(id)
	gauge, err := meter.Int64ObservableGauge(descriptor.Name,
		metric.WithDescription(descriptor.Description), metric.WithUnit(descriptor.Unit))
	if err != nil {
		return nil, fmt.Errorf("create %s gauge: %w", descriptor.Name, err)
	}
	return gauge, nil
}

// Run samples at once, then every interval, until ctx ends or Close is called. Its first
// Docker call happens here, so the caller runs it in a goroutine, off the boot path.
func (o *Observer) Run(parent context.Context) {
	o.lifecycleMu.Lock()
	if o.closed || o.done != nil {
		o.lifecycleMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	o.cancel, o.done = cancel, done
	o.lifecycleMu.Unlock()
	defer close(done)
	defer cancel()

	o.sample(ctx)
	ticker := time.NewTicker(o.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			o.sample(ctx)
		}
	}
}

// Close stops Run, waits for it, and unregisters the metric callback.
func (o *Observer) Close() error {
	o.lifecycleMu.Lock()
	if o.closed {
		o.lifecycleMu.Unlock()
		return nil
	}
	o.closed = true
	cancel, done := o.cancel, o.done
	o.lifecycleMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
	return o.registration.Unregister()
}

func (o *Observer) sample(parent context.Context) {
	o.sampleMu.Lock()
	defer o.sampleMu.Unlock()
	ctx, cancel := context.WithTimeout(parent, sampleTimeout)
	defer cancel()
	snapshot, err := o.read(ctx)
	if parent.Err() != nil {
		return
	}
	if err != nil {
		o.current.Store(nil)
		if !o.failing {
			o.logger.Warn("stack health: container metrics withheld until Docker answers", "err", err)
		}
		o.failing = true
		return
	}
	if o.failing {
		o.logger.Info("stack health: Docker answers again, container metrics recovered")
	}
	o.failing = false
	o.current.Store(&snapshot)
}

// read lists every container of the project the aura container belongs to, keyed by its
// folded service. Any Docker error fails the whole read.
func (o *Observer) read(ctx context.Context) (map[string]observation, error) {
	project, err := o.project(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := o.docker.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", projectLabel+"="+project),
	})
	if err != nil {
		return nil, fmt.Errorf("list the %s project: %w", project, err)
	}
	snapshot := make(map[string]observation, len(listed.Items))
	for _, item := range listed.Items {
		if item.Labels[oneOffLabel] == "True" {
			continue
		}
		res, err := o.docker.ContainerInspect(ctx, item.ID, client.ContainerInspectOptions{})
		if cerrdefs.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("inspect container %s: %w", item.ID, err)
		}
		service := obs.FoldAttribute(obs.AttributeContainer, item.Labels[serviceLabel])
		next := observationOf(res.Container.State)
		// Two containers can fold to one label (other, or a recreate caught mid-way). The
		// latest start wins, so the start series cannot flap into a false restart count.
		if previous, ok := snapshot[service]; !ok || next.startedAt > previous.startedAt {
			snapshot[service] = next
		}
	}
	return snapshot, nil
}

func (o *Observer) project(ctx context.Context) (string, error) {
	id, err := dockerfind.FindByName(ctx, o.docker, auraContainer)
	if err != nil {
		return "", fmt.Errorf("find the aura container: %w", err)
	}
	if id == "" {
		return "", errors.New("no container named aura")
	}
	res, err := o.docker.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return "", fmt.Errorf("inspect the aura container: %w", err)
	}
	if res.Container.Config == nil || res.Container.Config.Labels[projectLabel] == "" {
		return "", errors.New("the aura container has no Compose project label")
	}
	return res.Container.Config.Labels[projectLabel], nil
}

// observationOf reads health only while the container runs: a stopped container keeps the last
// health Docker recorded, a stale unhealthy (measured 2026-12-04 in internal/localsidecars). A
// restarting or paused one is stopped too, though Docker reports it Running: moby's
// SetRestarting leaves Running set between crashes, and the health it keeps is the last run's.
func observationOf(state *container.State) observation {
	if state == nil {
		return observation{state: stateStopped}
	}
	seen := observation{state: stateStopped, startedAt: unixSeconds(state.StartedAt)}
	if state.Running && !state.Restarting && !state.Paused {
		seen.state = healthState(state.Health)
	}
	return seen
}

func healthState(health *container.Health) string {
	if health == nil {
		return stateNone
	}
	switch health.Status {
	case container.Healthy:
		return stateHealthy
	case container.Unhealthy:
		return stateUnhealthy
	case container.Starting:
		return stateStarting
	default:
		return stateNone
	}
}

// unixSeconds is 0 for a container never started (Docker reports 0001-01-01) and for a
// value that does not parse: the start series is then omitted rather than guessed.
func unixSeconds(startedAt string) int64 {
	started, err := time.Parse(time.RFC3339Nano, startedAt)
	if err != nil || started.Unix() <= 0 {
		return 0
	}
	return started.Unix()
}

func (o *Observer) observe(_ context.Context, observer metric.Observer) error {
	current := o.current.Load()
	if current == nil {
		return nil
	}
	for service, c := range *current {
		name := attribute.String(string(obs.AttributeContainer), service)
		observer.ObserveInt64(o.health, 1, metric.WithAttributes(name, attribute.String(string(obs.AttributeState), c.state)))
		if c.startedAt > 0 {
			observer.ObserveInt64(o.started, c.startedAt, metric.WithAttributes(name))
		}
	}
	return nil
}
