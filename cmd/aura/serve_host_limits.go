package main

import (
	"cmp"
	"io/fs"
	"log/slog"
	"os"
	"runtime"
	"runtime/debug"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/hostlimits"
	"github.com/chetto1983/aura/internal/passwordqueue"
)

// The costs Aura's limits are sized from, measured 2026-12-26 with a stand-in model
// (prd.md §17): Aura idles at 62 MiB of RSS, a live run costs about 6 MiB plus its replay ring of
// up to 1 MiB, and a password hash holds 64 MiB, which the garbage collector lets double. Each
// constant is about twice its measured cost or more, for a real model's larger replies and for
// the heap the collector lets grow: 256 MiB for Aura at rest, 16 MiB a run, and 512 MiB a slot,
// four hashes' worth doubled.
const (
	baseMemory         = 256 << 20
	liveRunMemory      = 16 << 20
	passwordSlotMemory = 512 << 20
	// argon2id spreads one hash over four threads.
	threadsPerPassword = 4
	// The Go runtime's soft limit stays under the container's, for what is not Go heap.
	softLimitShare = 0.9
)

type hostLimits struct {
	softLimit     int64
	passwordSlots int
	liveRuns      int
}

// deriveHostLimits sizes the password queue from the CPUs and the memory Aura may use, and the
// live-run cap from that memory. liveRuns is AURA_AGUI_RUN_MAX_LIVE, 0 when unset; a set value is
// kept. Without a container limit Aura shares the host with the rest of the stack, so the cap is
// left to the run registry's default and no soft limit is set.
func deriveHostLimits(memory hostlimits.Memory, procs, liveRuns int) hostLimits {
	limits := hostLimits{
		passwordSlots: max(1, min(procs/threadsPerPassword, int(memory.Bytes/passwordSlotMemory))),
		liveRuns:      liveRuns,
	}
	if !memory.Limited {
		return limits
	}
	if limits.liveRuns <= 0 {
		limits.liveRuns = max(agui.DefaultRunMaxLive, int((memory.Bytes-baseMemory)/liveRunMemory))
	}
	limits.softLimit = int64(float64(memory.Bytes) * softLimitShare)
	return limits
}

// applyHostLimits sizes, at boot, what follows from Aura's memory under root (os.DirFS("/")): the
// Go runtime's soft limit (unless GOMEMLIMIT is set), the password queue and, when
// AURA_AGUI_RUN_MAX_LIVE is unset, the live-run cap. A memory that cannot be read leaves every
// limit at its default.
func applyHostLimits(cfg *config.Config, root fs.FS) {
	memory, err := hostlimits.ReadMemory(root)
	if err != nil {
		slog.Warn("aura serve: memory limit unknown, limits left at their defaults", "err", err)
		return
	}
	limits := deriveHostLimits(memory, runtime.GOMAXPROCS(0), cfg.AGUIRun.MaxLive)
	if limits.softLimit > 0 && os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(limits.softLimit)
	}
	passwordqueue.Size(limits.passwordSlots)
	cfg.AGUIRun.MaxLive = limits.liveRuns
	slog.Info("aura serve: limits sized from memory",
		"memory_bytes", memory.Bytes, "container_limit", memory.Limited,
		"go_memory_limit_bytes", debug.SetMemoryLimit(-1),
		"password_slots", passwordqueue.Slots(), "max_live_runs", cmp.Or(limits.liveRuns, agui.DefaultRunMaxLive))
}
