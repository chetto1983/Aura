package agui

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/conversations"
)

// The cockpit replaces its snapshot request when a turn ends, so the read it cancels is not a
// fault: no WARN for it. A real failure of the same reads still warns.
func TestSnapshotApprovalReadsWarnOnlyOnRealFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		err      error
		wantWarn bool
	}{
		"client cancelled":           {err: context.Canceled},
		"cancelled inside a wrapper": {err: errors.Join(errors.New("list"), context.Canceled)},
		"store failure":              {err: errors.New("connection reset"), wantWarn: true},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
			t.Cleanup(func() { slog.SetDefault(prev) })

			approvals := &fakeApprovalStore{err: tc.err}
			server := NewServer(nil, &fakeConvStore{
				known: map[string]bool{openCallThread: true},
				turns: map[string][]conversations.DisplayTurn{openCallThread: parkedThread("")},
			}, ServerConfig{})
			server.SetApprovalStore(approvals)
			server.SetToolApprovalCalls(approvals)
			servedSnapshotWire(t, server, openCallThread)

			for _, read := range []string{"list declined approvals", "list open parked calls", "list pending pauses"} {
				warned := strings.Contains(buf.String(), read)
				if warned != tc.wantWarn {
					t.Errorf("%q logged = %v, want %v\n%s", read, warned, tc.wantWarn, buf.String())
				}
			}
		})
	}
}

// The lab VM still logged "list turn attachments … context canceled" after the approval reads
// stopped warning: every additive read of the snapshot shares the rule.
func TestSnapshotTurnReadsWarnOnlyOnRealFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		err      error
		wantWarn bool
	}{
		"client cancelled": {err: context.Canceled},
		"store failure":    {err: errors.New("connection reset"), wantWarn: true},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
			t.Cleanup(func() { slog.SetDefault(prev) })

			server := NewServer(nil, &fakeConvStore{
				known:        map[string]bool{openCallThread: true},
				turns:        map[string][]conversations.DisplayTurn{openCallThread: parkedThread("")},
				reasoningErr: tc.err,
			}, ServerConfig{})
			servedSnapshotWire(t, server, openCallThread)

			if warned := strings.Contains(buf.String(), "list turn reasoning"); warned != tc.wantWarn {
				t.Errorf("reasoning read logged = %v, want %v\n%s", warned, tc.wantWarn, buf.String())
			}
		})
	}
}
