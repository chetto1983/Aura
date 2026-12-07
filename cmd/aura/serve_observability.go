package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/obs"
	"github.com/chetto1983/aura/internal/reasoningtrace"
	"github.com/chetto1983/aura/internal/retention"
	"github.com/chetto1983/aura/internal/stackhealth"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/moby/moby/client"
)

const observabilityShutdownTimeout = 5 * time.Second

var serveListenerBoundary = obs.NewGlobalBoundary("github.com/chetto1983/aura/cmd/aura", obs.BoundaryConfig{
	Operation: "listener_serve", Transport: "http", State: "running", Count: obs.ListenerTransitionsID,
})

type serveObservability struct {
	runtime      *obs.Runtime
	metrics      *privateMetricsComponent
	diskObserver diskObserverLifecycle
	backlog      observerStopper
	stackHealth  io.Closer
}

type diskObserverLifecycle interface {
	Start(context.Context)
	Stop()
}

type observerStopper interface {
	Stop()
}

func startServeObservability(
	ctx context.Context,
	cfg *config.Config,
	version string,
	pool *pgxpool.Pool,
	listen listenFunc,
) (*serveObservability, error) {
	if cfg == nil {
		return nil, errors.New("start serve observability: config is nil")
	}
	if pool == nil {
		return nil, errors.New("start serve observability: database pool is nil")
	}
	runtime, err := obs.InitRuntime(ctx, obs.Config{
		Service:          "aura",
		Version:          version,
		OtelExporter:     cfg.OtelExporter,
		OtelEndpoint:     cfg.OtelEndpoint,
		EnablePrometheus: true,
	})
	if err != nil {
		return nil, err
	}
	server := newMetricsServer(cfg.MetricsBind, runtime.MetricsHandler())
	listener, err := bindMetricsListener(server.Addr, listen)
	if err != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), observabilityShutdownTimeout)
		defer cancel()
		return nil, errors.Join(err, runtime.Shutdown(shutCtx))
	}
	diskObserver, err := retention.NewDiskObserver(retention.DiskObserverConfig{
		RunDir: cfg.RunDir,
		Thresholds: retention.DiskThresholds{
			Warn:         cfg.Retention.DiskWarnPercent,
			Urgent:       cfg.Retention.DiskUrgentPercent,
			StopOptional: cfg.Retention.DiskStopOptionalPercent,
		},
		SetOptionalTracesSuppressed: reasoningtrace.SetOptionalSuppressed,
	})
	if err != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), observabilityShutdownTimeout)
		defer cancel()
		return nil, errors.Join(err, listener.Close(), runtime.Shutdown(shutCtx))
	}
	backlog, err := retention.NewBacklogObserver(retention.NewStore(pool))
	if err != nil {
		diskObserver.Stop()
		shutCtx, cancel := context.WithTimeout(context.Background(), observabilityShutdownTimeout)
		defer cancel()
		return nil, errors.Join(err, listener.Close(), runtime.Shutdown(shutCtx))
	}
	diskObserver.Start(ctx)
	return &serveObservability{
		runtime:      runtime,
		metrics:      &privateMetricsComponent{listener: listener, server: server},
		diskObserver: diskObserver,
		backlog:      backlog,
		stackHealth:  startStackHealth(ctx),
	}, nil
}

// startStackHealth exports the health and start time of the stack's containers. Without a
// Docker client the metrics stay off, and an unreachable daemon only withholds them: neither
// fails the boot, and the first Docker call happens in Run's goroutine.
func startStackHealth(ctx context.Context) io.Closer {
	docker, err := dockerClientFromEnv()
	if err != nil {
		slog.Warn("aura serve: container health metrics off", "err", err)
		return nil
	}
	observer, err := stackhealth.NewObserver(stackhealth.Config{Docker: docker})
	if err != nil {
		slog.Warn("aura serve: container health metrics off", "err", err)
		_ = docker.Close()
		return nil
	}
	go observer.Run(ctx)
	return stackHealthCloser{observer: observer, docker: docker}
}

type stackHealthCloser struct {
	observer *stackhealth.Observer
	docker   *client.Client
}

func (s stackHealthCloser) Close() error { return errors.Join(s.observer.Close(), s.docker.Close()) }

func (o *serveObservability) closeStackHealth() {
	if o.stackHealth == nil {
		return
	}
	if err := o.stackHealth.Close(); err != nil {
		slog.Warn("aura serve: container health metrics close", "err", err)
	}
}

func (o *serveObservability) abort(ctx context.Context) error {
	if o == nil {
		return nil
	}
	var err error
	o.closeStackHealth()
	if o.backlog != nil {
		o.backlog.Stop()
	}
	if o.diskObserver != nil {
		o.diskObserver.Stop()
	}
	if o.metrics != nil && o.metrics.listener != nil {
		err = errors.Join(err, o.metrics.listener.Close())
	}
	if o.runtime != nil {
		err = errors.Join(err, o.runtime.Shutdown(ctx))
	}
	return err
}

func (o *serveObservability) stopMetrics(ctx context.Context) error {
	if o == nil || o.metrics == nil || o.metrics.server == nil {
		return nil
	}
	return o.metrics.server.Shutdown(ctx)
}

func (o *serveObservability) shutdownRuntime() {
	if o == nil {
		return
	}
	o.closeStackHealth()
	if o.backlog != nil {
		o.backlog.Stop()
	}
	if o.diskObserver != nil {
		o.diskObserver.Stop()
	}
	if o.runtime == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), observabilityShutdownTimeout)
	defer cancel()
	if err := o.runtime.Shutdown(ctx); err != nil {
		slog.Warn("aura serve: observability shutdown", "err", err)
	}
}

func (o *serveObservability) address() string {
	if o == nil || o.metrics == nil || o.metrics.server == nil {
		return ""
	}
	return o.metrics.server.Addr
}
