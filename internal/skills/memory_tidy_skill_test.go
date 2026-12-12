package skills

import (
	"strings"
	"testing"
)

// The tidy runs headless, so its skill is the only place its limits are stated to the model.
// These markers pin the ones the spec (2026-12-12-memory-tidy-design.md) makes binding: no
// forget in any form, a fold only on the stated evidence, a bounded run, and the weekly run left
// to the cockpit's switch (operator, 2026-12-12).
var memoryTidySkillMarkers = []string{
	"Never call `memory_forget`",
	"never put a `forget` operation",
	"**Same name, two spellings.**",
	"**A name and its longer form.**",
	"share at least one neighbour",
	"the same subject, predicate and object",
	"Otherwise it is a question",
	"at most 30 changes",
	"2,000 characters",
	"`covered: false`",
	"never in a report",
	"Write it for the person",
	"No `fact_key`",
	"unless the goal asks for another answer",
	"Do not schedule a job for",
	"### Duplicate entities",
	"### Predicate variants",
	"### Long statements",
	"### Relative dates",
	"### Two current values",
	"### Debris",
}

const memoryTidySkillBodyMaxLines = 120

func TestMemoryTidySkillStatesItsLimits(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := MaterializeBuiltins(dir); err != nil {
		t.Fatalf("MaterializeBuiltins: %v", err)
	}
	got, ok := NewLoader(Config{Roots: []string{dir}}).Get("memory-tidy-aura")
	if !ok {
		t.Fatal("memory-tidy-aura not found")
	}
	for _, marker := range memoryTidySkillMarkers {
		if !strings.Contains(got.Body, marker) {
			t.Errorf("memory-tidy-aura body lacks %q", marker)
		}
	}
	if lines := strings.Count(strings.TrimSpace(got.Body), "\n") + 1; lines > memoryTidySkillBodyMaxLines {
		t.Errorf("memory-tidy-aura body is %d lines, cap %d", lines, memoryTidySkillBodyMaxLines)
	}
}
