package prompt

import (
	"reflect"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

// TestBudgetDeferredToolsTailInject: the deferred-tool rule rides the trailing hint and
// never messages[0]. On a live turn 2026-08-03 the model, with the whole rule at token ~0
// of a 5.8k-token prefix, called shell_exec unloaded; so the rule stays next to the
// decision. The tool names left the tail on 2026-12-16 for tool_search's cached
// definition (prd.md §4): repeated every round, they were 19% of the full-price input.
func TestBudgetDeferredToolsTailInject(t *testing.T) {
	t.Parallel()
	b := NewPromptBuilder()
	reg := testRegistry()
	cfg := testConfig()

	hist := seedHistory()
	histLenBefore := len(hist)

	withRoster := b.Build(hist, reg, "openrouter", cfg, Budget{DeferredRule: true}, nil)
	none := b.Build(hist, reg, "openrouter", cfg, Budget{}, nil)

	if len(hist) != histLenBefore {
		t.Fatalf("Build mutated the caller history slice: len %d -> %d", histLenBefore, len(hist))
	}

	hRoster, err := PrefixHash(withRoster.Messages, []int{0})
	if err != nil {
		t.Fatalf("hash with roster: %v", err)
	}
	hNone, err := PrefixHash(none.Messages, []int{0})
	if err != nil {
		t.Fatalf("hash no roster: %v", err)
	}
	if hRoster != hNone {
		t.Fatalf("messages[0] drifted when DeferredRule was set: %s vs %s", hRoster, hNone)
	}
	if !reflect.DeepEqual(withRoster.Messages[0], none.Messages[0]) {
		t.Fatalf("messages[0] not byte-identical with DeferredRule set:\n got=%+v\nwant=%+v",
			withRoster.Messages[0], none.Messages[0])
	}

	if len(none.Messages) != histLenBefore {
		t.Fatalf("empty Budget appended a trailing message: got %d want %d", len(none.Messages), histLenBefore)
	}
	if len(withRoster.Messages) != histLenBefore+1 {
		t.Fatalf("DeferredRule build did not append exactly one hint: got %d want %d",
			len(withRoster.Messages), histLenBefore+1)
	}
	tail := withRoster.Messages[len(withRoster.Messages)-1]
	if tail.Role != llm.RoleUser {
		t.Fatalf("trailing hint role = %q, want user", tail.Role)
	}
	if !strings.Contains(tail.Content, "<deferred_tools>") || !strings.Contains(tail.Content, deferredToolsRubric) {
		t.Fatalf("trailing hint missing the rule, got: %q", tail.Content)
	}
	if strings.Contains(withRoster.Messages[0].Content, deferredToolsRubric) {
		t.Fatalf("the rule leaked into messages[0]: %q", withRoster.Messages[0].Content)
	}
}

// TestBudgetDeferredToolsRubric pins the three things the block must carry — they
// are the three Claude Code's own deferred-tool reminder carries, and each one is
// load-bearing on its own:
//
//	the consequence  — without it the model treats a direct call as worth a try;
//	the plural form  — "select:<name>[,<name>...]" is what makes ONE search load a
//	                   whole turn's worth of tools instead of one per round trip;
//	the rule last    — nearest the decision it governs.
func TestBudgetDeferredToolsRubric(t *testing.T) {
	t.Parallel()
	if !(Budget{DeferredRule: true}).present() {
		t.Fatal("Budget with DeferredRule should be present()")
	}
	if got := (Budget{}).block(); got != "" {
		t.Fatalf("zero Budget block() should be empty, got %q", got)
	}

	block := (Budget{DeferredRule: true}).block()
	for what, want := range map[string]string{
		"the refusal consequence":   "the call is refused",
		"the batched select syntax": "select:<name>[,<name>...]",
		"the per-tool round trip":   "one round trip per tool",
		"where the names are":       "tool_search's description",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("block() dropped %s (%q):\n%s", what, want, block)
		}
	}
	if strings.Contains(block, "- built-in") {
		t.Errorf("the tail carries tool names again:\n%s", block)
	}

	if other := (Budget{CurrentTime: "2026-08-03T00:00:00Z"}).block(); strings.Contains(other, "<deferred_tools>") {
		t.Errorf("no DeferredRule still rendered a block: %q", other)
	}

	// The rule is LAST in the block: closest to the turn it governs.
	full := Budget{Used: 1, Remaining: 2, Workspace: "/w", CurrentTime: "t", Today: "d",
		Sources: "[1] x", DeferredRule: true}.block()
	if !strings.HasSuffix(full, "</deferred_tools>") {
		t.Errorf("the rule must be the last hint in the block:\n%s", full)
	}
}
