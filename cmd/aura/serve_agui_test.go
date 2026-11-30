package main

import (
	"testing"

	"github.com/chetto1983/aura/internal/config"
)

// TestAGUIServerConfigReportsWhetherPoliciesAreEnforced pins the wiring behind the
// cockpit's notices: GET /api/me reports ServerConfig.PoliciesEnforced and GrantsApplied,
// and the daemon sets them from the deployment profile. Policies are false exactly where
// gateway.Decide skips the policies and the standing grants; grants are true only where the
// gateway reads them, which server_production never does (FW1b G-M9).
func TestAGUIServerConfigReportsWhetherPoliciesAreEnforced(t *testing.T) {
	for _, tc := range []struct {
		profile          config.RuntimeProfile
		policies, grants bool
	}{
		{config.ProfileDev, false, false},
		{config.ProfileLocalTrusted, false, false},
		{config.ProfileSingleUserHardened, true, true},
		{config.ProfileServerProduction, true, false},
	} {
		t.Run(string(tc.profile), func(t *testing.T) {
			got := aguiServerConfig(&config.Config{Profile: tc.profile}, nil, nil, nil)
			if got.PoliciesEnforced != tc.policies || got.GrantsApplied != tc.grants {
				t.Fatalf("PoliciesEnforced, GrantsApplied = %v, %v under %s, want %v, %v",
					got.PoliciesEnforced, got.GrantsApplied, tc.profile, tc.policies, tc.grants)
			}
		})
	}
}
