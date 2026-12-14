package skills

import (
	"strings"
	"testing"
)

// The briefing finds the mail, calendar and CRM tools through tool_search in plain words, so it works
// with whichever server provides them; naming one server's tools would tie it to that server.
func TestBriefingSkillNamesNoMCPTool(t *testing.T) {
	t.Parallel()
	raw, err := builtinFS.ReadFile("embed/briefing-aura/SKILL.md")
	if err != nil {
		t.Fatalf("read the embedded briefing skill: %v", err)
	}
	text := string(raw)
	for _, banned := range []string{"calendar__", "mail__", "crm__"} {
		if strings.Contains(text, banned) {
			t.Errorf("SKILL.md names a %q tool; it must find mail, calendar and CRM tools by asking tool_search in words", banned)
		}
	}
	for _, want := range []string{"`board`", "`tool_search`"} {
		if !strings.Contains(text, want) {
			t.Errorf("SKILL.md no longer names %s", want)
		}
	}
}
