package main

import (
	"testing"
	"time"
)

func TestPoolWorkersRefusesWhatIsNotAWholeNumberUpToTheCap(t *testing.T) {
	for raw, want := range map[string]int{"": 0, " ": 0, "1": 1, " 8 ": 8, "64": 64} {
		if got, err := poolWorkers(raw); err != nil || got != want {
			t.Errorf("poolWorkers(%q) = %d, %v, want %d", raw, got, err, want)
		}
	}
	for _, raw := range []string{"0", "-2", "1.5", "four", "65", "1000000000"} {
		if _, err := poolWorkers(raw); err == nil {
			t.Errorf("poolWorkers(%q) accepted a value that is not a whole number from 1 to 64", raw)
		}
	}
}

func TestFullPassIntervalRefusesOutsideTheFloorAndAWeek(t *testing.T) {
	for raw, want := range map[string]time.Duration{"": 0, "60": time.Minute, "1800": 30 * time.Minute, "90.5": 90500 * time.Millisecond, "604800": 7 * 24 * time.Hour} {
		if got, err := fullPassInterval(raw); err != nil || got != want {
			t.Errorf("fullPassInterval(%q) = %v, %v, want %v", raw, got, err, want)
		}
	}
	for _, raw := range []string{"59", "0", "-60", "NaN", "Inf", "soon", "604801", "1e19"} {
		if _, err := fullPassInterval(raw); err == nil {
			t.Errorf("fullPassInterval(%q) accepted a value outside 60 s to a week, or not a number", raw)
		}
	}
}
