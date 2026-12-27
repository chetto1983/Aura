package modules

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
)

type fakeRow struct {
	row Row
	err error
}

func (f *fakeRow) Installation(ctx context.Context) (Row, error) {
	if err := ctx.Err(); err != nil {
		return Row{}, err
	}
	return f.row, f.err
}

func TestGateFollowsTheRow(t *testing.T) {
	rows := &fakeRow{}
	g := NewGate(rows)
	if !g.On(t.Context(), CRM) || !slices.Equal(g.Names(t.Context()), []string{CRM}) {
		t.Fatal("a module nobody turned off is not on")
	}
	rows.row.Off = []string{CRM}
	if g.On(t.Context(), CRM) {
		t.Fatal("a module turned off is still on")
	}
	if names := g.Names(t.Context()); names == nil || len(names) != 0 {
		t.Fatalf("Names = %#v, want an empty list that is not nil", names)
	}
}

func TestGateKeepsTheLastAnswerWhenTheReadFails(t *testing.T) {
	for _, off := range [][]string{nil, {CRM}} {
		rows := &fakeRow{row: Row{Off: off}}
		g := NewGate(rows)
		before := g.On(t.Context(), CRM)
		rows.err, rows.row = errors.New("connection refused"), Row{}
		if after := g.On(t.Context(), CRM); after != before {
			t.Fatalf("off=%v: a failed read changed the answer from %v to %v", off, before, after)
		}
	}
}

func TestGateIsOnBeforeAnyAnswer(t *testing.T) {
	if !NewGate(&fakeRow{err: errors.New("starting up")}).On(t.Context(), CRM) {
		t.Fatal("a database that has not answered yet turned a module off")
	}
}

func TestNilGateIsOn(t *testing.T) {
	var g *Gate
	if !g.On(t.Context(), CRM) || g.RecipeOff(t.Context(), mcp.SourceRecipeCRM) || g.SkillOff(t.Context(), "crm-aura") {
		t.Fatal("a process without a database turned a module off")
	}
}

func TestUnknownModuleIsOff(t *testing.T) {
	if NewGate(&fakeRow{}).On(t.Context(), "cmms") {
		t.Fatal("a name that is no module is on")
	}
}

// A person who closes the page while the row is being read is not a lost database.
func TestGateAnswersACallerThatGaveUp(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if NewGate(&fakeRow{row: Row{Off: []string{CRM}}}).On(ctx, CRM) {
		t.Fatal("a cancelled caller read the module as on")
	}
}

func TestGateNamesTheRecipeAndTheSkillOfAModule(t *testing.T) {
	g := NewGate(&fakeRow{row: Row{Off: []string{CRM}}})
	for source, want := range map[string]bool{
		mcp.SourceRecipeCRM: true, " " + mcp.SourceRecipeCRM: true, "recipe:memory": false, "": false,
	} {
		if got := g.RecipeOff(t.Context(), source); got != want {
			t.Errorf("RecipeOff(%q) = %v, want %v", source, got, want)
		}
	}
	for skill, want := range map[string]bool{"crm-aura": true, "memory-aura": false, "": false} {
		if got := g.SkillOff(t.Context(), skill); got != want {
			t.Errorf("SkillOff(%q) = %v, want %v", skill, got, want)
		}
	}
}
