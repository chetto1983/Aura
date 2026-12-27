package main

// serve_sidecars.go starts the loop that stops a local model sidecar while the cockpit routes
// its backend to the cloud, and a module's containers while the module is off
// (internal/localsidecars), and hands its status to the cockpit.

import (
	"context"
	"log/slog"
	"maps"
	"os"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/localsidecars"
)

// wireLocalSidecars runs only in the appliance (AURA_IN_CONTAINER=1): a native `aura serve`
// shares its machine's Docker with whatever else runs there, and never stops those containers.
// The loop ends with ctx, and never holds the boot. It is nil when it does not run.
func wireLocalSidecars(ctx context.Context, server *agui.Server, wanted localsidecars.WantedFunc, sidecars []localsidecars.Sidecar) *localsidecars.Loop {
	if os.Getenv("AURA_IN_CONTAINER") != "1" {
		return nil
	}
	cli, err := dockerClientFromEnv()
	if err != nil {
		slog.Error("aura: local model sidecars left as they are: no docker client", "err", err)
		return nil
	}
	loop := localsidecars.NewLoop(localsidecars.NewDockerEngine(cli), wanted, sidecars)
	go func() {
		loop.Run(ctx)
		_ = cli.Close()
	}()
	server.SetSidecars(func() []agui.SidecarStatus { return sidecarStatuses(loop.Snapshot()) })
	return loop
}

// sidecarsWanted routes a sidecar locally while the running daemon does (boot) or the saved
// settings do. aura-media-index reads aura.settings on each run, so STT saved back to local
// reaches it before the restart that applies it here (prd.md §17, 2026-12-04). The saved route
// is what a fresh process reads: baseline, the configuration before aura.settings, with the
// rows on top. A nil baseline falls back to boot.
func sidecarsWanted(boot, baseline *config.Config, rows func(context.Context) ([]sqlc.AuraSettings, error)) localsidecars.WantedFunc {
	if baseline == nil {
		baseline = boot
	}
	bootWanted := localsidecars.Wanted(boot)
	unreadable := false // read and written only by the loop's goroutine
	return func(ctx context.Context) map[localsidecars.Backend]bool {
		wanted := maps.Clone(bootWanted)
		saved, err := rows(ctx)
		if err != nil {
			// aura-media-index cannot read the table either, so the boot route is the only one.
			if !unreadable {
				slog.Warn("aura: local model sidecars follow the boot route: aura.settings unreadable", "err", err)
			}
			unreadable = true
			return wanted
		}
		unreadable = false
		for backend, local := range localsidecars.Wanted(savedSpeechRoute(baseline, saved)) {
			wanted[backend] = wanted[backend] || local
		}
		return wanted
	}
}

// savedSpeechRoute applies the stored speech rows to baseline's speech fields, as
// settings.OverlayEnv and config.Load do for a fresh process.
func savedSpeechRoute(baseline *config.Config, rows []sqlc.AuraSettings) *config.Config {
	saved := config.Config{
		STTBaseURL: baseline.STTBaseURL, STTCloudModel: baseline.STTCloudModel,
		TTSBaseURL: baseline.TTSBaseURL, TTSModel: baseline.TTSModel,
	}
	for _, row := range rows {
		switch row.Key {
		case "AURA_STT_CLOUD_MODEL":
			saved.STTCloudModel = row.Value
		case "AURA_TTS_MODEL":
			saved.TTSModel = row.Value
		}
	}
	return &saved
}

func sidecarStatuses(snapshot []localsidecars.Status) []agui.SidecarStatus {
	out := make([]agui.SidecarStatus, 0, len(snapshot))
	for _, st := range snapshot {
		out = append(out, agui.SidecarStatus{Name: st.Name, Backend: string(st.Backend), Wanted: st.Wanted, State: st.State, Health: st.Health})
	}
	return out
}
