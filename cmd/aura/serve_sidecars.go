package main

// serve_sidecars.go starts the loop that stops a local model sidecar while the cockpit routes
// its backend to the cloud (internal/localsidecars), and hands its status to the cockpit.

import (
	"context"
	"log/slog"
	"os"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/localsidecars"
)

// wireLocalSidecars runs only in the appliance (AURA_IN_CONTAINER=1): a native `aura serve`
// shares its machine's Docker with whatever else runs there, and never stops those containers.
// The loop ends with ctx, and never holds the boot.
func wireLocalSidecars(ctx context.Context, server *agui.Server, cfg *config.Config) {
	if os.Getenv("AURA_IN_CONTAINER") != "1" {
		return
	}
	cli, err := dockerClientFromEnv()
	if err != nil {
		slog.Error("aura: local model sidecars left as they are: no docker client", "err", err)
		return
	}
	loop := localsidecars.NewLoop(localsidecars.NewDockerEngine(cli), localsidecars.Wanted(cfg), localsidecars.DefaultSidecars())
	go func() {
		loop.Run(ctx)
		_ = cli.Close()
	}()
	server.SetSidecars(func() []agui.SidecarStatus { return sidecarStatuses(loop.Snapshot()) })
}

func sidecarStatuses(snapshot []localsidecars.Status) []agui.SidecarStatus {
	out := make([]agui.SidecarStatus, 0, len(snapshot))
	for _, st := range snapshot {
		out = append(out, agui.SidecarStatus{Name: st.Name, Backend: string(st.Backend), Wanted: st.Wanted, State: st.State, Health: st.Health})
	}
	return out
}
