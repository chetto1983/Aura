package main

import (
	"fmt"
	"math"
	"strconv"
	"testing"
)

// scripts/agent_memory_eval_protocol.py reads the same variable for the scored gate, so the
// Go test and the evaluator never disagree on the ceiling.
const memorySearchP95Env = "AURA_MEMORY_SEARCH_P95_MS"

func memorySearchP95CeilingMS(raw string, set bool) (float64, error) {
	if !set {
		return 1000, nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("%s=%q is not a number", memorySearchP95Env, raw)
	}
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0, fmt.Errorf("%s=%q must be a finite positive number of milliseconds", memorySearchP95Env, raw)
	}
	return value, nil
}

func TestMemorySearchP95CeilingReadsItsSetting(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		set  bool
		want float64
	}{
		{want: 1000},
		{raw: "3000", set: true, want: 3000},
	} {
		got, err := memorySearchP95CeilingMS(tc.raw, tc.set)
		if err != nil || got != tc.want {
			t.Errorf("memorySearchP95CeilingMS(%q, %v) = %v, %v; want %v", tc.raw, tc.set, got, err, tc.want)
		}
	}
	for _, raw := range []string{"", "abc", "0", "-5", "NaN", "Inf"} {
		if got, err := memorySearchP95CeilingMS(raw, true); err == nil {
			t.Errorf("memorySearchP95CeilingMS(%q) = %v, want an error", raw, got)
		}
	}
}
