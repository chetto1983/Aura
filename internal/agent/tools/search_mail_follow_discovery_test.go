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

// Asked to send a mail and to be told if nobody answered by 23:00, Aura proposed a scheduled task (lab
// VM, 2026-12-30). The scheduler names mail_follow for it, and naming it there must not put the
// scheduler ahead of it in the search.
func TestToolSearchFindsMailFollowAheadOfTheScheduler(t *testing.T) {
	if rule := "is mail_follow (find it with tool_search), never a task"; !strings.Contains((&TaskTool{}).Spec().Description, rule) {
		t.Errorf("the scheduler does not say %q", rule)
	}
	reg := NewRegistry()
	for _, spec := range loadManifestFixture(t) {
		if spec.Name != "task" {
			reg.Register(manifestTool{spec: spec})
		}
	}
	reg.Register(&TaskTool{})
	reg.Register(&MailFollowTool{})
	ts := &ToolSearch{Registry: reg}
	for _, q := range []string{
		"mail_follow", "segui la mail e avvisami se non risponde entro stasera",
		"follow a mail and tell me if nobody answers",
	} {
		names := searchNames(ts, q)
		follow, task := slices.Index(names, "mail_follow"), slices.Index(names, "task")
		if follow < 0 || (task >= 0 && task < follow) {
			t.Errorf("tool_search(%q) = %s, want mail_follow, ahead of task", q, strings.Join(names, ","))
		}
	}
}
