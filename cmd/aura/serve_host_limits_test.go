package main

import (
	"testing"

	"github.com/chetto1983/aura/internal/hostlimits"
)

func TestHostLimitsFollowTheMemory(t *testing.T) {
	const mib = int64(1) << 20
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
		{"a small cap keeps today's floor", hostlimits.Memory{Bytes: 384 * mib, Limited: true}, 4, 0,
			hostLimits{softLimit: 345 * mib, passwordSlots: 1, liveRuns: minLiveRuns}},
		{"a set cap is kept", hostlimits.Memory{Bytes: 3072 * mib, Limited: true}, 3, 40,
			hostLimits{softLimit: 2764 * mib, passwordSlots: 1, liveRuns: 40}},
		{"no container limit keeps the defaults", hostlimits.Memory{Bytes: 16384 * mib}, 4, 0,
			hostLimits{passwordSlots: 1, liveRuns: minLiveRuns}},
		{"no container limit keeps a set cap", hostlimits.Memory{Bytes: 16384 * mib}, 8, 24,
			hostLimits{passwordSlots: 2, liveRuns: 24}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := deriveHostLimits(tc.memory, tc.procs, tc.liveRuns)
			tc.want.memory = tc.memory
			if got.softLimit/mib != tc.want.softLimit/mib || got.passwordSlots != tc.want.passwordSlots || got.liveRuns != tc.want.liveRuns {
				t.Fatalf("deriveHostLimits = soft %d MiB, %d slots, %d runs; want soft %d MiB, %d slots, %d runs",
					got.softLimit/mib, got.passwordSlots, got.liveRuns, tc.want.softLimit/mib, tc.want.passwordSlots, tc.want.liveRuns)
			}
		})
	}
}
