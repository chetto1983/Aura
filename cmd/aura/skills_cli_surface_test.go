package main

import (
	"strings"
	"testing"
)

// skills_cli_surface_test.go guards the CLI surface amendment #97 removed. It had no test
// before it was deleted — which is the finding, not an aside: the approve command could be
// removed without reddening anything.

// TestSkillsUsageDropsApprove pins the operator-facing usage line. `aura skills approve`
// is gone (a skill is live when written), and a usage string that still advertises it
// would send the operator to a command that exits 1. The surviving verbs are listed
// explicitly so a future removal has to be deliberate.
func TestSkillsUsageDropsApprove(t *testing.T) {
	t.Parallel()
	if strings.Contains(skillsUsage, "approve") {
		t.Fatalf("skills usage still advertises approve:\n%s", skillsUsage)
	}
	for _, verb := range []string{"list", "info", "create", "update", "delete", "always", "snippet", "audit"} {
		if !strings.Contains(skillsUsage, verb) {
			t.Errorf("skills usage lost the %q verb:\n%s", verb, skillsUsage)
		}
	}
}
