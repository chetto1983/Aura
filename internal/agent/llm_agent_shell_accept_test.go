package agent

import (
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/llm"
)

// park runs the park round of calls and returns the pause of the parked call.
func (f *shellFixture) park(calls ...llm.ToolCall) ([]*Event, *AwaitingInput) {
	f.t.Helper()
	evs := runAgent(f.t, f.agent(nil, nil, callsRound(calls...)), personCtx())
	pauses := pausesIn(evs)
	if len(pauses) != 1 || pauses[0].Approval == nil {
		f.t.Fatalf("pauses = %+v, want one parked call", pauses)
	}
	return evs, pauses[0]
}

// accept runs the continuation of the parked turn the operator accepted, as the runner builds it
// from the record: the loaded history ends with the parked turn and its siblings' results.
func (f *shellFixture) accept(calls []llm.ToolCall, p *AwaitingInput, answered ...string) []*Event {
	f.t.Helper()
	ap := p.Approval
	accepted := tools.ApprovedCall{
		ConversationID: f.sessionID, ToolCallID: p.ToolCallID, ToolName: ap.ToolName,
		Arguments: ap.ExecuteArgs, Fingerprint: ap.Fingerprint, OperatorID: "11111111-1111-4111-8111-111111111111",
		Scope: "once", Brief: approvaltext.Brief(ap.Presentation), Binding: ap.Binding, RanNote: ap.RanNote,
	}
	return runAgent(f.t, f.agent(parkedHistory(calls, answered...), []tools.ApprovedCall{accepted}), personCtx())
}

// The tool source parks on every profile, so its accept runs on every profile too.
func TestAuthorizedDestructiveCommandRunsAndSaysWhere(t *testing.T) {
	for _, profile := range []config.RuntimeProfile{config.ProfileDev, config.ProfileSingleUserHardened, config.ProfileServerProduction} {
		t.Run(string(profile), func(t *testing.T) {
			f := newShellFixture(t, profile)
			f.track("cd /workspace/proj")
			rm := toolCall("R", "shell_exec", rmBuildArgs)
			_, p := f.park(rm)
			evs := f.accept([]llm.ToolCall{rm}, p)

			end := toolEnd(t, evs, "R")
			if end.Refused || !strings.HasPrefix(end.ResultPreview, "[Aura ran it in /workspace/proj]\n") {
				t.Fatalf("R = %+v, want its preview to start with where Aura ran it", end)
			}
			if !strings.Contains(end.HistoryContent, "[Aura ran it in /workspace/proj]") {
				t.Fatalf("the model reads %q, without the ran note", end.HistoryContent)
			}
			if got := f.box.Commands(); !slices.Equal(got, []string{"/workspace: cd /workspace/proj", "/workspace/proj: rm -rf build"}) {
				t.Fatalf("the box ran %v, want the rm once in the reviewed cwd", got)
			}
		})
	}
}

// No note claims a run that did not happen: the box was unreachable at the accept.
func TestAnAcceptedCallThatDidNotRunHasNoRanNote(t *testing.T) {
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	f.track("cd /workspace/proj")
	rm := toolCall("R", "shell_exec", rmBuildArgs)
	_, p := f.park(rm)
	f.box.ResolveErr = errDockerDown
	end := toolEnd(t, f.accept([]llm.ToolCall{rm}, p), "R")

	if !strings.Contains(end.ResultPreview, "sandbox_unavailable") || strings.Contains(end.ResultPreview, "[Aura ran it") {
		t.Fatalf("R = %q, want the sandbox refusal with no ran note", end.ResultPreview)
	}
}

// N3: [cd proj, rm -rf build]. The cd runs in the park round, after the review pinned the rm to
// the directory before it, so the accept refuses rather than delete a different build.
func TestShellReviewAfterACdSiblingDoesNotRunInTheOldCwd(t *testing.T) {
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	f.track("cd /workspace")
	cd, rm := toolCall("C", "shell_exec", `{"command":"cd proj"}`), toolCall("R", "shell_exec", rmBuildArgs)
	_, p := f.park(cd, rm)
	if p.ToolCallID != "R" || p.Approval.Presentation.Params["cwd"] != "/workspace" {
		t.Fatalf("card = %+v, want the rm shown in the directory before the cd", p.Approval.Presentation)
	}
	end := toolEnd(t, f.accept([]llm.ToolCall{cd, rm}, p, "C"), "R")

	want := "`rm -rf build` was approved for /workspace but the shell is now in /workspace/proj: it was not run. Call it again if it is still needed."
	if end.Refused || !strings.Contains(end.Error, want) || strings.Contains(end.ResultPreview, "[Aura ran it") {
		t.Fatalf("R = %+v, want the D23 refusal %q", end, want)
	}
	if got := f.box.Commands(); !slices.Equal(got, []string{"/workspace: cd /workspace", "/workspace: cd proj"}) {
		t.Fatalf("the box ran %v, want no rm", got)
	}
}

// Ruling T12-C1: the conversation's first shell calls, nothing tracked yet. The card shows the
// box's starting directory, and the cd that ran in the park round moved the shell, so the accept
// refuses rather than delete proj/build.
func TestFirstShellCallsAfterACdSiblingDoNotRunInTheOldCwd(t *testing.T) {
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	cd, rm := toolCall("C", "shell_exec", `{"command":"cd proj"}`), toolCall("R", "shell_exec", rmBuildArgs)
	_, p := f.park(cd, rm)
	if p.Approval.Presentation.Params["cwd"] != "/workspace" || p.Approval.Binding != "tracked-cwd:" {
		t.Fatalf("approval = %+v, want the starting directory on the card, bound to nothing tracked", p.Approval)
	}
	end := toolEnd(t, f.accept([]llm.ToolCall{cd, rm}, p, "C"), "R")

	want := "`rm -rf build` was approved for /workspace but the shell is now in /workspace/proj: it was not run. Call it again if it is still needed."
	if !strings.Contains(end.Error, want) {
		t.Fatalf("R = %+v, want the D23 refusal %q", end, want)
	}
	if got := f.box.Commands(); !slices.Equal(got, []string{"/workspace: cd proj"}) {
		t.Fatalf("the box ran %v, want no rm", got)
	}
}

// The same first call with no cd before it runs where its card said: the starting directory.
func TestFirstShellCallRunsInTheStartingDirectory(t *testing.T) {
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	rm := toolCall("R", "shell_exec", rmBuildArgs)
	_, p := f.park(rm)
	end := toolEnd(t, f.accept([]llm.ToolCall{rm}, p), "R")

	if !strings.HasPrefix(end.ResultPreview, "[Aura ran it in /workspace]\n") {
		t.Fatalf("R = %q, want it run in the starting directory", end.ResultPreview)
	}
	if got := f.box.Commands(); !slices.Equal(got, []string{"/workspace: rm -rf build"}) {
		t.Fatalf("the box ran %v", got)
	}
}

// The converse, [rm -rf build (parked), cd other]: shell_exec writes, so the batch runs in order
// and the cd is held behind the parked rm (ruling T3-I1). It never moves the shell, and the
// accept runs the rm where its card said.
func TestCdAfterAParkedShellCallIsHeldAndTheAcceptRunsWhereTheCardSaid(t *testing.T) {
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	f.track("cd /workspace/proj")
	rm, cd := toolCall("R", "shell_exec", rmBuildArgs), toolCall("C", "shell_exec", `{"command":"cd /workspace/other"}`)
	evs, p := f.park(rm, cd)
	if held := toolEnd(t, evs, "C"); !held.Held || !strings.HasPrefix(held.ResultPreview, "Not run: ") {
		t.Fatalf("C = %+v, want it held behind the parked rm", held)
	}
	f.accept([]llm.ToolCall{rm, cd}, p, "C")
	if got := f.box.Commands(); !slices.Equal(got, []string{"/workspace: cd /workspace/proj", "/workspace/proj: rm -rf build"}) {
		t.Fatalf("the box ran %v, want the rm alone, in the card's directory", got)
	}
}

// A cwd the model wrote has no binding: the accept runs there after a sibling cd.
func TestExplicitCwdIsNotRebound(t *testing.T) {
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	f.track("cd /workspace")
	cd := toolCall("C", "shell_exec", `{"command":"cd proj"}`)
	rm := toolCall("R", "shell_exec", `{"command":"rm -rf build","cwd":"/workspace/out"}`)
	_, p := f.park(cd, rm)
	if p.Approval.Binding != "" || p.Approval.Presentation.Params["cwd"] != "/workspace/out" {
		t.Fatalf("approval = %+v, want the model's cwd and no binding", p.Approval)
	}
	end := toolEnd(t, f.accept([]llm.ToolCall{cd, rm}, p, "C"), "R")
	if !strings.HasPrefix(end.ResultPreview, "[Aura ran it in /workspace/out]\n") {
		t.Fatalf("R = %q, want it run in the model's cwd", end.ResultPreview)
	}
	if got := f.box.Commands(); !slices.Equal(got, []string{"/workspace: cd /workspace", "/workspace: cd proj", "/workspace/out: rm -rf build"}) {
		t.Fatalf("the box ran %v", got)
	}
}
