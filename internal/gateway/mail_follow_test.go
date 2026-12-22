package gateway

import (
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/scoring"
)

// A follow-up is the person's own reversible note: nothing here sends or deletes mail.
func TestMailFollowIsNotGated(t *testing.T) {
	spec := (&tools.MailFollowTool{}).Spec()
	for raw, want := range map[string]scoring.RiskTier{
		`{"action":"follow"}`: scoring.Normal,
		`{"action":"stop"}`:   scoring.Normal,
		`{"action":"list"}`:   scoring.Safe,
		`{"action":"purge"}`:  scoring.Risky,
	} {
		if got := classify(spec, []byte(raw)); got != want {
			t.Errorf("classify(%s) = %v, want %v", raw, got, want)
		}
	}
	covered := map[string]bool{}
	for action := range mailFollowFixedTiers {
		covered[action] = true
	}
	assertSameActions(t, "mail_follow", actionEnum(t, spec), covered)
}
