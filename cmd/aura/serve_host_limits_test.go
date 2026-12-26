package main

import (
	"runtime/debug"
	"testing"
	"testing/fstest"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/hostlimits"
	"github.com/chetto1983/aura/internal/passwordqueue"
)

const mib = int64(1) << 20

func TestHostLimitsFollowTheMemory(t *testing.T) {
	cases := []struct {
		name     string
		memory   hostlimits.Memory
		procs    int
		liveRuns int
		want     hostLimits
	}{
		{"today's appliance cap", hostlimits.Memory{Bytes: 768 * mib, Limited: true}, 1, 0,
			hostLimits{softLimit: 691 * mib, passwordSlots: 1, liveRuns: 32}},
		{"a 3 GiB cap on 3 CPUs", hostlimits.Memory{Bytes: 3072 * mib, Limited: true}, 3, 0,
			hostLimits{softLimit: 2764 * mib, passwordSlots: 1, liveRuns: 176}},
		{"8 CPUs and 4 GiB", hostlimits.Memory{Bytes: 4096 * mib, Limited: true}, 8, 0,
			hostLimits{softLimit: 3686 * mib, passwordSlots: 2, liveRuns: 240}},
		{"a small cap keeps the registry's floor", hostlimits.Memory{Bytes: 384 * mib, Limited: true}, 4, 0,
			hostLimits{softLimit: 345 * mib, passwordSlots: 1, liveRuns: agui.DefaultRunMaxLive}},
		{"a set cap is kept", hostlimits.Memory{Bytes: 3072 * mib, Limited: true}, 3, 40,
			hostLimits{softLimit: 2764 * mib, passwordSlots: 1, liveRuns: 40}},
		{"no container limit leaves the cap to the registry", hostlimits.Memory{Bytes: 16384 * mib}, 4, 0,
			hostLimits{passwordSlots: 1, liveRuns: 0}},
		{"no container limit keeps a set cap", hostlimits.Memory{Bytes: 16384 * mib}, 8, 24,
			hostLimits{passwordSlots: 2, liveRuns: 24}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := deriveHostLimits(tc.memory, tc.procs, tc.liveRuns)
			got.softLimit, tc.want.softLimit = got.softLimit/mib, tc.want.softLimit/mib
			if got != tc.want {
				t.Fatalf("deriveHostLimits = %+v (soft limit in MiB), want %+v", got, tc.want)
			}
		})
	}
}

// The process-wide limits applyHostLimits sets are put back after each case.
func applyOn(t *testing.T, files fstest.MapFS) *config.Config {
	t.Helper()
	before := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(before); passwordqueue.Size(1) })
	passwordqueue.Size(7)
	cfg := &config.Config{}
	applyHostLimits(cfg, files)
	return cfg
}

func TestApplyHostLimitsSizesTheProcessFromItsCgroup(t *testing.T) {
	limited := fstest.MapFS{
		"proc/meminfo":             {Data: []byte("MemTotal: 16777216 kB\n")},
		"sys/fs/cgroup/memory.max": {Data: []byte("805306368\n")},
	}
	t.Run("a container limit", func(t *testing.T) {
		t.Setenv("GOMEMLIMIT", "")
		cfg := applyOn(t, limited)
		if cfg.AGUIRun.MaxLive != 32 || passwordqueue.Slots() != 1 || debug.SetMemoryLimit(-1)/mib != 691 {
			t.Fatalf("max live %d, %d slots, soft limit %d MiB; want 32, 1, 691",
				cfg.AGUIRun.MaxLive, passwordqueue.Slots(), debug.SetMemoryLimit(-1)/mib)
		}
	})
	t.Run("GOMEMLIMIT set keeps the runtime's limit", func(t *testing.T) {
		t.Setenv("GOMEMLIMIT", "900MiB")
		before := debug.SetMemoryLimit(-1)
		applyOn(t, limited)
		if got := debug.SetMemoryLimit(-1); got != before {
			t.Fatalf("soft limit moved to %d with GOMEMLIMIT set", got)
		}
	})
	t.Run("an unreadable host keeps every default", func(t *testing.T) {
		cfg := applyOn(t, fstest.MapFS{})
		if cfg.AGUIRun.MaxLive != 0 || passwordqueue.Slots() != 7 {
			t.Fatalf("max live %d, %d slots; want both untouched", cfg.AGUIRun.MaxLive, passwordqueue.Slots())
		}
	})
}
