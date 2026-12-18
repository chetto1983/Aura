package docfields

import (
	"testing"
	"time"
)

func TestQuietTrustsARecordForLessThanTheSafetyInterval(t *testing.T) {
	at := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	sig := librarySignature{documents: 3, lastIndexed: "2026-12-18 09:59:59.000"}
	for _, tc := range []struct {
		name  string
		age   time.Duration
		sig   librarySignature
		quiet bool
	}{
		{"just recorded", 0, sig, true},
		{"a moment before the interval ends", dueReadEvery - time.Nanosecond, sig, true},
		{"at the interval", dueReadEvery, sig, false},
		{"recorded after the clock", -time.Nanosecond, sig, false},
		{"another document count", time.Second, librarySignature{documents: 4, lastIndexed: sig.lastIndexed}, false},
		{"another newest stamp", time.Second, librarySignature{documents: 3, lastIndexed: "2026-12-18 10:00:00.000"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := at
			s := &Store{now: func() time.Time { return now }, quietAt: map[string]quietRecord{}}
			s.recordQuiet("id", sig)
			now = at.Add(tc.age)
			if got := s.quiet("id", tc.sig); got != tc.quiet {
				t.Fatalf("quiet = %v, want %v", got, tc.quiet)
			}
		})
	}
}

func TestQuietForgetsAndKeepsIdentitiesApart(t *testing.T) {
	s := New(nil)
	sig := librarySignature{documents: 1, lastIndexed: "2026-12-18 10:00:00.000"}
	s.recordQuiet("a", sig)
	if s.quiet("b", sig) {
		t.Fatal("another identity read as quiet")
	}
	s.forgetQuiet("a")
	if s.quiet("a", sig) {
		t.Fatal("a forgotten identity read as quiet")
	}
}
