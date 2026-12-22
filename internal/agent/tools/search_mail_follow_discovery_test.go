package tools

import (
	"slices"
	"strings"
	"testing"
)

// mail_follow is deferred and shares "mail" with the mail server's 70 tools, so it is ranked over
// the deployed corpus: a request to follow a mail must still reach it.
func TestToolSearchFindsMailFollowOverTheMailTools(t *testing.T) {
	reg := NewRegistry()
	for _, spec := range loadManifestFixture(t) {
		reg.Register(manifestTool{spec: spec})
	}
	reg.Register(&MailFollowTool{})
	ts := &ToolSearch{Registry: reg}
	for _, q := range []string{
		"segui mail", "segui la mail che ho mandato", "attese risposta sollecito",
		"waiting for reply", "follow up on an email",
	} {
		if names := searchNames(ts, q); !slices.Contains(names, "mail_follow") {
			t.Errorf("tool_search(%q) = %s, want mail_follow among the results", q, strings.Join(names, ","))
		} else {
			t.Logf("%q: %s", q, strings.Join(names, ","))
		}
	}
}
