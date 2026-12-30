package tools

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// fakeSwarmRunner records whether Run was invoked so the goals-cap test can assert
// the over-cap path short-circuits BEFORE any engine call.
type fakeSwarmRunner struct {
	called     bool
	gotTitle   string
	gotGoals   []string
	gotContext string
}

func (f *fakeSwarmRunner) Run(ctx context.Context, title string, goals []string, context string) (ToolResult, error) {
	f.called = true
	f.gotTitle = title
	f.gotGoals = goals
	f.gotContext = context
	return NewResult(ctx, `[]`)
}

// TestSwarmSpawnDescriptionLiteral asserts the Deferred Description carries the four
// D-24 anti-over-spawn phrases (the finalizeNudge substring-assert idiom). These are
// load-bearing: BM25 indexes the description, and the model relies on them to avoid
// over-spawning trivial work.
func TestSwarmSpawnDescriptionLiteral(t *testing.T) {
	desc := (&SwarmSpawn{}).Spec().Description
	phrases := []string{
		"2 or more independent, self-contained subtasks",  // >=2 independent self-contained subtasks
		"answer it directly yourself instead of spawning", // simple single task = answer directly
		"complete, standalone brief",                      // each goal a complete brief (objective + output + boundaries)
		"the worker cannot see the conversation",          // worker cannot see the conversation
	}
	for _, p := range phrases {
		if !strings.Contains(desc, p) {
			t.Errorf("swarm_spawn Description missing D-24 phrase %q\nfull: %s", p, desc)
		}
	}
}

// A research that takes many searches fills the conversation with passages and pages it reads once:
// on the 2026-12-16 ERB run, qst_0209 and qst_0489 made 20-24 document searches in the main
// context. The search tools say when the work belongs in a worker, and swarm_spawn takes it.
func TestSearchToolsSendLongResearchToAWorker(t *testing.T) {
	descriptions := map[string]string{
		"document_search": (&DocumentSearch{}).Spec().Description,
		"web_search":      (&WebSearch{}).Spec().Description,
	}
	for name, desc := range descriptions {
		if !strings.Contains(desc, "call swarm_spawn with one goal") {
			t.Errorf("%s never sends a long research to a worker:\n%s", name, desc)
		}
	}
	if desc := (&SwarmSpawn{}).Spec().Description; !strings.Contains(desc, "ONE research subtask") {
		t.Errorf("swarm_spawn never takes a single research subtask:\n%s", desc)
	}
}

// TestSwarmSpawnGoalsCap asserts an over-cap call returns a model-readable error
// string and NEVER reaches the runner (D-13).
func TestSwarmSpawnGoalsCap(t *testing.T) {
	r := &fakeSwarmRunner{}
	tool := &SwarmSpawn{Runner: r, Caps: SwarmCaps{MaxGoals: 2}}
	ctx := ctxWith(t, "sess-swarm", "call-swarm")

	res, err := tool.Execute(ctx, json.RawMessage(`{"goals":["a","b","c"]}`))
	if err != nil {
		t.Fatalf("over-cap goals must be a model-readable inline error, not a Go error: %v", err)
	}
	if r.called {
		t.Fatal("the runner must NOT be invoked when goals exceed the cap (D-13)")
	}
	if !strings.HasPrefix(res.Preview, "error: too many goals") {
		t.Fatalf("preview = %q, want an `error: too many goals` string", res.Preview)
	}
	if !strings.Contains(res.Preview, "AURA_SWARM_MAX_GOALS") {
		t.Errorf("the cap error should name AURA_SWARM_MAX_GOALS for the operator: %q", res.Preview)
	}
}

// TestSwarmSpawnDelegatesUnderCap asserts a valid goals array reaches the runner
// verbatim (the happy path the engine drives).
func TestSwarmSpawnDelegatesUnderCap(t *testing.T) {
	r := &fakeSwarmRunner{}
	tool := &SwarmSpawn{Runner: r, Caps: SwarmCaps{MaxGoals: 8}}
	ctx := ctxWith(t, "sess-swarm", "call-swarm")

	if _, err := tool.Execute(ctx, json.RawMessage(`{"goals":["x","y"]}`)); err != nil {
		t.Fatalf("under-cap Execute: %v", err)
	}
	if !r.called {
		t.Fatal("a valid goals array must be delegated to the runner")
	}
	if len(r.gotGoals) != 2 || r.gotGoals[0] != "x" || r.gotGoals[1] != "y" {
		t.Fatalf("runner got goals %v, want [x y]", r.gotGoals)
	}
}

// TestSwarmSpawnDelegatesContext asserts the SWARM-01 context arg reaches the
// runner verbatim, alongside goals — the widened swarmRunner seam, not a
// second parameter path.
func TestSwarmSpawnDelegatesContext(t *testing.T) {
	r := &fakeSwarmRunner{}
	tool := &SwarmSpawn{Runner: r, Caps: SwarmCaps{MaxGoals: 8}}
	ctx := ctxWith(t, "sess-swarm", "call-swarm")

	if _, err := tool.Execute(ctx, json.RawMessage(`{"goals":["x"],"context":"path=/a/b"}`)); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if r.gotContext != "path=/a/b" {
		t.Fatalf("runner got context %q, want %q", r.gotContext, "path=/a/b")
	}
}

// A job's row is named by its title or its first goal, so no goal may be blank.
func TestSwarmSpawnRefusesABlankGoal(t *testing.T) {
	r := &fakeSwarmRunner{}
	tool := &SwarmSpawn{Runner: r, Caps: SwarmCaps{MaxGoals: 8}}
	ctx := ctxWith(t, "sess-swarm", "call-swarm")
	for _, args := range []string{`{"title":"t","goals":[""]}`, `{"goals":["cerca","  \n\t "]}`} {
		res, err := tool.Execute(ctx, json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s: a blank goal is the model's to read, not a Go error: %v", args, err)
		}
		if r.called || !strings.HasPrefix(res.Preview, "error: a goal is blank") {
			t.Fatalf("%s: preview %q, runner called %v", args, res.Preview, r.called)
		}
	}
}

// The title reaches the runner as the model wrote it, and the schema asks for it; a call without
// one is still a call.
func TestSwarmSpawnTitleArgument(t *testing.T) {
	r := &fakeSwarmRunner{}
	tool := &SwarmSpawn{Runner: r, Caps: SwarmCaps{MaxGoals: 8}}
	ctx := ctxWith(t, "sess-swarm", "call-swarm")

	if _, err := tool.Execute(ctx, json.RawMessage(`{"title":"Tre mini PC","goals":["x"]}`)); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if r.gotTitle != "Tre mini PC" {
		t.Fatalf("runner got title %q", r.gotTitle)
	}
	if _, err := tool.Execute(ctx, json.RawMessage(`{"goals":["x"]}`)); err != nil || r.gotTitle != "" {
		t.Fatalf("a call without a title: title %q, err %v", r.gotTitle, err)
	}
	var schema struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(tool.Spec().Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(schema.Required, "title") {
		t.Fatalf("required = %v, want title among them", schema.Required)
	}
}

// TestSwarmSpawnSchema asserts the tool is always loaded (the model never loaded it when
// deferred, lab VM 2026-12-18), a goals array with required:["goals"], and NO tier key (D-03).
func TestSwarmSpawnSchema(t *testing.T) {
	s := (&SwarmSpawn{}).Spec()
	if s.Name != "swarm_spawn" {
		t.Fatalf("name = %q, want swarm_spawn", s.Name)
	}
	if s.Deferred {
		t.Fatal("swarm_spawn must be always loaded, so the model sees when to delegate")
	}

	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if err := json.Unmarshal(s.Parameters, &schema); err != nil {
		t.Fatalf("unmarshal Parameters: %v", err)
	}
	if _, ok := schema.Properties["goals"]; !ok {
		t.Fatal("Parameters must declare a goals property")
	}
	if _, ok := schema.Properties["tier"]; ok {
		t.Fatal("Parameters must NOT declare a tier property (D-03 — no tier in v1)")
	}
	if !slices.Equal(schema.Required, []string{"title", "goals"}) {
		t.Fatalf("required = %v, want [title goals]", schema.Required)
	}
}

// TestSwarmSpawnMissingRunner asserts a nil runner (composition-root wiring bug) is a
// real Go error, distinct from the inline domain errors.
func TestSwarmSpawnMissingRunner(t *testing.T) {
	tool := &SwarmSpawn{Runner: nil, Caps: SwarmCaps{MaxGoals: 8}}
	ctx := ctxWith(t, "sess-swarm", "call-swarm")
	if _, err := tool.Execute(ctx, json.RawMessage(`{"goals":["x"]}`)); err == nil {
		t.Fatal("a nil runner must surface as a Go error (wiring bug), not a silent no-op")
	}
}
