package usersandbox

import (
	"context"
	"fmt"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

// BoxState is whether an identity's box can answer without being started.
type BoxState string

const (
	// BoxRunning is a box that can be asked something now.
	BoxRunning BoxState = "running"
	// BoxStarting is a box Docker is bringing back by itself. A created one is not: nothing
	// starts it until a tool does.
	BoxStarting BoxState = "starting"
	// BoxStopped includes a box that does not exist and a paused one.
	BoxStopped BoxState = "stopped"
)

// BoxState reads the state of the caller's box of kind. It starts, creates and records nothing,
// so a page that only looks wakes no box.
func (r *SandboxRouter) BoxState(ctx context.Context, kind BoxKind) (BoxState, error) {
	b, ok := backendAs[interface {
		BoxState(context.Context, string, BoxKind) (BoxState, error)
	}](r)
	if !ok {
		return "", errBackendUnavailable
	}
	return b.BoxState(ctx, r.identityID(ctx), kind)
}

// BoxState finds the box by name and inspects it. It takes no identity lock, so a look never
// waits behind the Resolve that is starting the box.
func (b *DockerBackend) BoxState(ctx context.Context, identityID string, kind BoxKind) (BoxState, error) {
	id, err := b.findBox(ctx, workspaceName(identityID, kind))
	if err != nil {
		return "", fmt.Errorf("box state: %w", err)
	}
	if id == "" {
		return BoxStopped, nil
	}
	ins, err := b.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if cerrdefs.IsNotFound(err) {
		return BoxStopped, nil
	}
	if err != nil {
		return "", fmt.Errorf("box state: %w", err)
	}
	switch state := ins.Container.State; {
	case state == nil:
		return BoxStopped, nil
	case state.Restarting:
		return BoxStarting, nil
	case state.Running && !state.Paused:
		return BoxRunning, nil
	default:
		return BoxStopped, nil
	}
}
