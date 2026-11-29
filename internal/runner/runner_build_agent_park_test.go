package runner

import (
	"context"
	"testing"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
)

// AD-M5, the production switch: a turn's agent parks a call that needs the operator exactly when
// the record store is wired, since a parked call without its record could never be resolved.
// Without the store the gated call goes to its dispatch, as before the switch, and nothing parks.
func TestBuildAgentParksOnlyWithTheStore(t *testing.T) {
	for _, tc := range []struct {
		name      string
		withStore bool
	}{
		{name: "with the record store", withStore: true},
		{name: "without it", withStore: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newParkHarness(t, nil, agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs))
			if !tc.withStore {
				h.r.toolApprovals = nil
			}
			evs, err := drain(h.r.Turn(context.Background(), h.convID, new("remove the obsolete skill")))
			if err != nil {
				t.Fatalf("turn: %v", err)
			}
			if parked := parkedTurnEvents(evs); (parked == 1) != tc.withStore || parked > 1 {
				t.Fatalf("ParkedTurn events = %d, want %v", parked, tc.withStore)
			}
			if records := len(h.committer.records); (records == 1) != tc.withStore {
				t.Fatalf("records = %d, want one only with the store", records)
			}
		})
	}
}

func parkedTurnEvents(evs []*agent.Event) int {
	n := 0
	for _, ev := range evs {
		if ev.Actions.ParkedTurn != nil {
			n++
		}
	}
	return n
}
