package modules

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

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

// newGate is a gate on the installation's first day, when the trial allows every module.
func newGate(rows *fakeRow) *Gate {
	rows.row.CreatedAt = now
	return NewGate(rows, LicenceKey, func() time.Time { return now })
}

func TestGateFollowsTheRow(t *testing.T) {
	rows := &fakeRow{}
	g := newGate(rows)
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
		g := newGate(rows)
		before := g.On(t.Context(), CRM)
		rows.err, rows.row = errors.New("connection refused"), Row{}
		if after := g.On(t.Context(), CRM); after != before {
			t.Fatalf("off=%v: a failed read changed the answer from %v to %v", off, before, after)
		}
	}
}

func TestGateIsOnBeforeAnyAnswer(t *testing.T) {
	if !newGate(&fakeRow{err: errors.New("starting up")}).On(t.Context(), CRM) {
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
	if newGate(&fakeRow{}).On(t.Context(), "cmms") {
		t.Fatal("a name that is no module is on")
	}
}

// A person who closes the page while the row is being read is not a lost database.
func TestGateAnswersACallerThatGaveUp(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if newGate(&fakeRow{row: Row{Off: []string{CRM}}}).On(ctx, CRM) {
		t.Fatal("a cancelled caller read the module as on")
	}
}

func TestGateNamesTheRecipeAndTheSkillOfAModule(t *testing.T) {
	g := newGate(&fakeRow{row: Row{Off: []string{CRM}}})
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

// With nobody touching anything, the last day of the trial turns the module off and a licence
// turns it back on; what the administrator turned off stays off either way.
func TestGateFollowsTheLicence(t *testing.T) {
	public, private := keyPair(t)
	clock := now
	rows := &fakeRow{row: Row{InstallationID: thisInstallation, CreatedAt: now}}
	g := NewGate(rows, public, func() time.Time { return clock })
	if !g.On(t.Context(), CRM) {
		t.Fatal("off on the first day of the trial")
	}
	clock = now.Add(31 * day)
	if g.On(t.Context(), CRM) {
		t.Fatal("on after the trial, with no licence")
	}
	rows.row.Licence = sign(t, private, thisInstallation, nil, CRM)
	if !g.On(t.Context(), CRM) {
		t.Fatal("off with a licence that names it")
	}
	rows.row.Off = []string{CRM}
	if g.On(t.Context(), CRM) {
		t.Fatal("the licence turned on what the administrator turned off")
	}
}

func TestGateInstallation(t *testing.T) {
	public, private := keyPair(t)
	rows := &fakeRow{row: Row{
		InstallationID: thisInstallation, CreatedAt: now.Add(-90 * day),
		Licence: sign(t, private, thisInstallation, in(day), CRM), Off: []string{CRM},
	}}
	g := NewGate(rows, public, func() time.Time { return now })
	got, err := g.Installation(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := State{Name: CRM, Allowed: true, Reason: ReasonLicensed, Until: now.Add(day)}
	if got.ID != thisInstallation || got.Customer != "Officina Prova" || len(got.Modules) != 1 || got.Modules[0] != want {
		t.Fatalf("Installation = %+v, want %+v", got, want)
	}
	if err := g.Accept(t.Context(), sign(t, private, otherInstallation, nil, CRM)); !errors.Is(err, ErrOtherInstallation) {
		t.Fatalf("Accept of another's = %v", err)
	}
	rows.err = errors.New("down")
	if _, err := g.Installation(t.Context()); err == nil {
		t.Fatal("a failed read was shown as an answer")
	}
	if err := g.Accept(t.Context(), rows.row.Licence); err == nil {
		t.Fatal("a licence was accepted for an installation that could not be read")
	}
}
