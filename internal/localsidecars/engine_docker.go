package localsidecars

import (
	"context"
	"errors"

	"github.com/chetto1983/aura/internal/dockerfind"
	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

var errMissing = errors.New("no container with that name")

type dockerEngine struct{ cli *client.Client }

// NewDockerEngine is the Engine over the Docker daemon cli dials.
func NewDockerEngine(cli *client.Client) Engine { return dockerEngine{cli: cli} }

// Observe reads the container's state through inspect: the list summary carries health only
// since API 1.52, and a client's Docker may be older.
func (e dockerEngine) Observe(ctx context.Context, name string) (Observed, error) {
	id, err := dockerfind.FindByName(ctx, e.cli, name)
	if err != nil || id == "" {
		return Observed{}, err
	}
	res, err := e.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if cerrdefs.IsNotFound(err) {
		return Observed{}, nil
	}
	if err != nil {
		return Observed{}, err
	}
	state := res.Container.State
	if state == nil || !state.Running {
		return Observed{Exists: true, Health: HealthNone}, nil
	}
	health := HealthNone
	if state.Health != nil {
		switch h := string(state.Health.Status); h {
		case HealthHealthy, HealthStarting, HealthUnhealthy:
			health = h
		}
	}
	return Observed{Exists: true, Running: true, Health: health}, nil
}

// Start starts the existing container. A container already running answers 304, which the
// client reads as success.
func (e dockerEngine) Start(ctx context.Context, name string) error {
	id, err := e.find(ctx, name)
	if err != nil {
		return err
	}
	_, err = e.cli.ContainerStart(ctx, id, client.ContainerStartOptions{})
	return err
}

// Stop stops the container with its own stop timeout, then Docker's default.
func (e dockerEngine) Stop(ctx context.Context, name string) error {
	id, err := e.find(ctx, name)
	if err != nil {
		return err
	}
	_, err = e.cli.ContainerStop(ctx, id, client.ContainerStopOptions{})
	return err
}

func (e dockerEngine) find(ctx context.Context, name string) (string, error) {
	id, err := dockerfind.FindByName(ctx, e.cli, name)
	if err == nil && id == "" {
		return "", errMissing
	}
	return id, err
}
