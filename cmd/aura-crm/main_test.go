package main

import (
	"strings"
	"testing"
)

// The updater reads the refusal and shows it to an administrator. The answers of a real database are
// crmdb's (TestCheckAnswersAsReadyAndOnlyReads).
func TestCommandRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		args    []string
		changes map[string]string
		want    string
	}{
		"another word":                       {args: []string{"migrate"}, want: "check"},
		"a word too many":                    {args: []string{"check", "again"}, want: "check"},
		"an environment the service refuses": {[]string{"check"}, map[string]string{"AURA_CRM_BASE_URL": ""}, "AURA_CRM_BASE_URL is not set"},
		"a database that does not answer":    {args: []string{"check"}, want: "read the CRM database's tables"},
	} {
		t.Run(name, func(t *testing.T) {
			setEnv(t, c.changes)
			var out strings.Builder
			err := command(t.Context(), c.args, &out)
			if out.Len() > 0 {
				t.Errorf("a refusal answered %q", out.String())
			}
			if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), password) {
				t.Fatalf("command = %v, want %q and no password", err, c.want)
			}
		})
	}
}

// deploy/aura-crm-cutover.sh takes these lines and no others.
func TestTheAnswerIsWhatTheUpdaterReads(t *testing.T) {
	for want, leaves := range map[string]map[string]int64{
		"checked\n": nil,
		"goes ai_summaries 2\ngoes favorites 1\nchecked\n": {"favorites": 1, "ai_summaries": 2},
	} {
		var out strings.Builder
		if err := writeAnswer(&out, leaves); err != nil || out.String() != want {
			t.Errorf("the answer = %q, %v, want %q", out.String(), err, want)
		}
	}
}
