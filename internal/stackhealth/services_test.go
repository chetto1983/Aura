package stackhealth

import "testing"

func TestFoldServiceFoldsUnknownNamesToOther(t *testing.T) {
	cases := map[string]string{
		"aura":              "aura",
		"arcadedb-mcp":      "arcadedb-mcp",
		"aura-arcadedb-mcp": "other",
		"Aura":              "other",
		"":                  "other",
		"tenant/secret-123": "other",
	}
	for name, want := range cases {
		if got := FoldService(name); got != want {
			t.Errorf("FoldService(%q) = %q, want %q", name, got, want)
		}
	}
}
