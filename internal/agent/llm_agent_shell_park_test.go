package agent

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest/shellbox"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/google/uuid"
)

const (
	rmBuildArgs   = `{"command":"rm -rf build"}`
	shellRmPolicy = `(?i)\brm\s+-rf\b`
)

var errDockerDown = errors.New("dockerd down")

// shellFixture is one conversation with the real shell_exec over a shellbox.Box. Every agent it
// builds shares the session and the shell, so the tracked cwd carries from the park round to
// the accept as it does in a running process.
type shellFixture struct {
	t         *testing.T
	box       *shellbox.Box
	shell     *tools.ShellExec
	gw        *gateway.Gateway
	sessionID string
	runDir    string
}

func newShellFixture(t *testing.T, profile config.RuntimeProfile) *shellFixture {
	t.Helper()
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", shellRmPolicy)
	box := &shellbox.Box{}
	return &shellFixture{
		t: t, box: box, shell: box.Shell(), gw: gateway.New(profile, &fakeReserveStore{}),
		sessionID: uuid.Must(uuid.NewV7()).String(), runDir: t.TempDir(),
	}
}

// agent builds a turn of the conversation: history is what it loads, approved what it runs first.
func (f *shellFixture) agent(history []llm.Message, approved []tools.ApprovedCall, rounds ...[]llm.Chunk) *LlmAgent {
	registry := tools.NewRegistry()
	registry.Register(tools.TextResponse{})
	registry.Register(f.shell)
	if history == nil {
		history = []llm.Message{{Role: llm.RoleUser, Content: "clean the build"}}
	}
	return NewLlmAgent(LlmAgentConfig{
		Client: &parkClient{rounds: rounds}, LLM: llm.Config{Model: "m", Provider: "test", TotalTimeoutSec: 30},
		Registry: registry, PreviewCap: 2048, RunDir: f.runDir, SessionID: f.sessionID,
		UserTurns: history, Gateway: f.gw, ParkApprovals: true, ApprovedCalls: approved,
	})
}

// track runs a command the operator never needs to see, so the shell tracks the directory it
// ends in, as an earlier call of the conversation would.
func (f *shellFixture) track(command string) {
	f.t.Helper()
	ctx := tools.WithToolCallContext(ownerCtx(), f.sessionID, "track-"+uuid.NewString(), f.runDir, 2048)
	if _, err := f.shell.Execute(ctx, json.RawMessage(`{"command":"`+command+`"}`)); err != nil {
		f.t.Fatalf("track %q: %v", command, err)
	}
}

func runAgent(t *testing.T, a *LlmAgent, ctx context.Context) []*Event {
	t.Helper()
	evs, err := collectInternal(a.Run(InvocationContext{Ctx: ctx, RequestID: uuid.Must(uuid.NewV7()), Budget: testBudget(t)}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return evs
}

// toolEnd returns the End event of a call.
func toolEnd(t *testing.T, evs []*Event, callID string) *ToolInvocation {
	t.Helper()
	for _, ev := range evs {
		if ti := ev.Actions.ToolInvocation; ti != nil && ti.Event == ToolInvocationEnd && ti.ToolCallID == callID {
			return ti
		}
	}
	t.Fatalf("no End event for %s", callID)
	return nil
}

func shellCard(cwd, command string) approvaltext.Presentation {
	return approvaltext.Presentation{Key: approvaltext.ShellKey, Params: map[string]string{
		"cwd": cwd, "command": command, "digest": tools.ShellApprovalDigest(command, cwd),
	}}
}

// AM-4: the review runs in pauseCalls with the call's own context, so it reads the directory the
// conversation's last cd left the shell in.
func TestShellReviewBindsTheTrackedBoxCwd(t *testing.T) {
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	f.track("cd /workspace/proj")
	pauses, _ := f.agent(nil, nil).pauseCalls(personCtx(), []llm.ToolCall{toolCall("R", "shell_exec", rmBuildArgs)})
	if len(pauses) != 1 || pauses[0].approval == nil {
		t.Fatalf("pauses = %+v, want the rm parked", pauses)
	}
	approval := pauses[0].approval
	if string(approval.ExecuteArgs) != `{"command":"rm -rf build","cwd":"/workspace/proj"}` ||
		approval.Fingerprint != tools.CallFingerprint(approval.ExecuteArgs) {
		t.Fatalf("ExecuteArgs %s, fingerprint %s; want the tracked cwd pinned and fingerprinted", approval.ExecuteArgs, approval.Fingerprint)
	}
	if approval.Binding != "tracked-cwd:/workspace/proj" || approval.RanNote != "in /workspace/proj" ||
		approval.Source != approvalSourceTool || approval.ToolName != "shell_exec" {
		t.Fatalf("approval = %+v", approval)
	}
	if got := f.box.Commands(); !slices.Equal(got, []string{"/workspace: cd /workspace/proj"}) {
		t.Fatalf("the box ran %v, want only the cd", got)
	}
}

// D14 (spec at 6d5f72b4c): under server_production the gateway never parks, and the tool's own
// need still reaches the operator. Its card offers exactly one explicit choice, once: a grant is
// only ever the gateway's, and no surface may answer a destructive card by free text (T12-C4).
func TestToolSourceParksUnderServerProduction(t *testing.T) {
	for _, profile := range []config.RuntimeProfile{config.ProfileServerProduction, config.ProfileDev} {
		t.Run(string(profile), func(t *testing.T) {
			f := newShellFixture(t, profile)
			f.track("cd /workspace/proj")
			evs := runAgent(t, f.agent(nil, nil, callsRound(toolCall("R", "shell_exec", rmBuildArgs))), personCtx())

			pauses := pausesIn(evs)
			if len(pauses) != 1 || pauses[0].Approval == nil || pauses[0].ToolCallID != "R" {
				t.Fatalf("pauses = %+v, want one card for R", pauses)
			}
			p, card := pauses[0], shellCard("/workspace/proj", "rm -rf build")
			if p.Approval.Source != approvalSourceTool || p.Approval.Presentation.Key != card.Key ||
				!maps.Equal(p.Approval.Presentation.Params, card.Params) || p.Approval.SubjectTool != "" {
				t.Fatalf("approval = %+v, want the shell's own card", p.Approval)
			}
			if p.Kind != tools.KindApproval || p.Priority != 80 || !strings.Contains(p.Question, "rm -rf build") ||
				len(p.Options) != 1 || p.Options[0].Value != "gateway_scope:once:shell_exec" || p.Options[0].Label != "Approve once" {
				t.Fatalf("pause = %+v, want an approval whose one option is once", p)
			}
			key := gateway.ReservationKey{ConversationID: f.sessionID, ToolCallID: "R"}
			if review, err := f.gw.Review(personCtx(), f.shell.Spec(), json.RawMessage(rmBuildArgs), key, nil); err != nil || review.Needed {
				t.Fatalf("the gateway's own review = %+v, %v; want it to park nothing", review, err)
			}
			if got := f.box.Commands(); len(got) != 1 {
				t.Fatalf("the box ran %v, want only the cd", got)
			}
		})
	}
}

// L4: a call the gateway would refuse at dispatch shows no card that could never run.
func TestToolSourceDoesNotParkWhatTheGatewayRefuses(t *testing.T) {
	f := newShellFixture(t, config.ProfileServerProduction)
	f.gw.SetPolicyStore(askPolicies{})
	a := f.agent(nil, nil, callsRound(toolCall("R", "shell_exec", rmBuildArgs)))
	evs := runAgent(t, a, personCtx())

	if pauses := pausesIn(evs); len(pauses) != 0 || hasParkedTurn(evs) {
		t.Fatalf("parked %+v; want no card and no record", pauses)
	}
	if end := toolEnd(t, evs, "R"); !end.Refused || !strings.Contains(end.Error, "no interactive approver") {
		t.Fatalf("R = %+v, want the gateway's no_approver refusal", end)
	}
	if got := f.box.Commands(); len(got) != 0 {
		t.Fatalf("the box ran %v", got)
	}
}

// D16 closed for the shell: an ask policy and the tool's own need give one card, the tool's, with
// the gateway's scope options and grant subject.
func TestAskPolicyOnShellGivesOneCardWithOptions(t *testing.T) {
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	f.gw.SetPolicyStore(askPolicies{})
	f.track("cd /workspace/proj")
	evs := runAgent(t, f.agent(nil, nil, callsRound(toolCall("R", "shell_exec", rmBuildArgs))), personCtx())

	pauses := pausesIn(evs)
	if len(pauses) != 1 || pauses[0].Approval == nil {
		t.Fatalf("pauses = %+v, want one card", pauses)
	}
	p := pauses[0]
	if p.Approval.Source != approvalSourceTool || p.Approval.Presentation.Key != approvaltext.ShellKey ||
		p.Approval.SubjectTool != "shell_exec" {
		t.Fatalf("approval = %+v, want the shell's card on the gateway's subject", p.Approval)
	}
	key := gateway.ReservationKey{ConversationID: f.sessionID, ToolCallID: "R"}
	review, err := f.gw.Review(personCtx(), f.shell.Spec(), json.RawMessage(rmBuildArgs), key, nil)
	if err != nil || !review.Needed {
		t.Fatalf("gateway review = %+v, %v; want it to ask too", review, err)
	}
	if len(p.Options) != len(review.Options) || len(p.Options) != 2 {
		t.Fatalf("options = %+v, want the gateway's %+v (once and session, no always under ask)", p.Options, review.Options)
	}
	for i, o := range review.Options {
		if p.Options[i].Value != o.Value || p.Options[i].Label != o.Label {
			t.Fatalf("option %d = %+v, want %+v", i, p.Options[i], o)
		}
	}
}

// F-1 (live, 2026-11-30): an ask policy on a harmless command showed the gateway's generic card,
// which names the argument and not the command. The operator ruled that the shell's own card shows
// it instead: command, cwd and digest, with the gateway's options and subject.
func TestAskPolicyOnAHarmlessCommandShowsTheShellCard(t *testing.T) {
	const echoArgs = `{"command":"echo hi"}`
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	f.gw.SetPolicyStore(askPolicies{})
	f.track("cd /workspace/proj")
	evs := runAgent(t, f.agent(nil, nil, callsRound(toolCall("R", "shell_exec", echoArgs))), personCtx())

	pauses := pausesIn(evs)
	if len(pauses) != 1 || pauses[0].Approval == nil {
		t.Fatalf("pauses = %+v, want one card", pauses)
	}
	p := pauses[0]
	if p.Approval.Source != approvalSourceGateway || p.Approval.Presentation.Key != approvaltext.ShellKey ||
		p.Approval.SubjectTool != "shell_exec" {
		t.Fatalf("approval = %+v, want the shell's card on the gateway's source and subject", p.Approval)
	}
	if params := p.Approval.Presentation.Params; params["command"] != "echo hi" || params["cwd"] != "/workspace/proj" ||
		params["digest"] != tools.ShellApprovalDigest("echo hi", "/workspace/proj") {
		t.Fatalf("card params = %+v, want the command, its cwd and their digest", params)
	}
	if !strings.Contains(p.Question, "cwd: /workspace/proj\ncommand:\necho hi") {
		t.Fatalf("question = %q, want the command and its cwd", p.Question)
	}
	var executed map[string]string
	if err := json.Unmarshal(p.Approval.ExecuteArgs, &executed); err != nil || executed["cwd"] != "/workspace/proj" {
		t.Fatalf("execute args = %s, %v; want the cwd the card shows", p.Approval.ExecuteArgs, err)
	}
	key := gateway.ReservationKey{ConversationID: f.sessionID, ToolCallID: "R"}
	review, err := f.gw.Review(personCtx(), f.shell.Spec(), json.RawMessage(echoArgs), key, nil)
	if err != nil || !review.Needed || len(p.Options) != len(review.Options) {
		t.Fatalf("options = %+v, gateway review = %+v, %v; want the gateway's options", p.Options, review, err)
	}
	if got := f.box.Commands(); slices.Contains(got, "echo hi") {
		t.Fatalf("the box ran %v before the accept", got)
	}
}

// T8-Q1: a review the tool cannot complete refuses the call with its own words, and parks nothing.
func TestShellReviewErrorRefusesTheCall(t *testing.T) {
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	f.box.ResolveErr = errDockerDown
	evs := runAgent(t, f.agent(nil, nil, callsRound(toolCall("R", "shell_exec", rmBuildArgs))), personCtx())

	if pauses := pausesIn(evs); len(pauses) != 0 || hasParkedTurn(evs) {
		t.Fatalf("parked %+v", pauses)
	}
	if end := toolEnd(t, evs, "R"); !end.Refused || !strings.Contains(end.ResultPreview, "Refused before the operator was asked: ") ||
		!strings.Contains(end.ResultPreview, errDockerDown.Error()) {
		t.Fatalf("R = %+v, want the review's error verbatim", end)
	}
}

// T8-W3: the tool source parks only the model's own top-level calls. A delegated dispatch's
// destructive command is refused and writes no record.
func TestDelegatedDestructiveShellIsRefusedAndParksNothing(t *testing.T) {
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	evs := runAgent(t, f.agent(nil, nil, callsRound(toolCall("R", "shell_exec", rmBuildArgs))), tools.WithDelegatedDispatch(personCtx()))

	if pauses := pausesIn(evs); len(pauses) != 0 || hasParkedTurn(evs) {
		t.Fatalf("parked %+v", pauses)
	}
	if end := toolEnd(t, evs, "R"); !end.Refused || !strings.Contains(end.Error, "the operator is not in this run") {
		t.Fatalf("R = %+v, want the operator-required refusal", end)
	}
	if got := f.box.Commands(); len(got) != 0 {
		t.Fatalf("the box ran %v", got)
	}
}

// Without the operator a destructive command never runs, whatever the profile: the tool refuses
// it at its own Execute, and the refusal is marked as one (the ledger reads gateway_verdict=deny).
func TestUnauthorizedDestructiveCommandIsRefused(t *testing.T) {
	for _, profile := range []config.RuntimeProfile{config.ProfileDev, config.ProfileSingleUserHardened, config.ProfileServerProduction} {
		t.Run(string(profile), func(t *testing.T) {
			f := newShellFixture(t, profile)
			evs := runAgent(t, f.agent(nil, nil, callsRound(toolCall("R", "shell_exec", rmBuildArgs))), ownerCtx())

			if pauses := pausesIn(evs); len(pauses) != 0 || hasParkedTurn(evs) {
				t.Fatalf("a headless run parked %+v", pauses)
			}
			end := toolEnd(t, evs, "R")
			want := "shell_exec `rm -rf build` in /workspace needs the operator's approval and the operator is not in this run: it was not run."
			if !end.Refused || !strings.Contains(end.Error, want) {
				t.Fatalf("R = %+v, want the refusal %q", end, want)
			}
			if got := f.box.Commands(); len(got) != 0 {
				t.Fatalf("the box ran %v", got)
			}
		})
	}
}

// The source the agent stamps is the record's own value, which the runner stores as is.
func TestApprovalSourceIsTheRecordsToolSource(t *testing.T) {
	if approvalSourceTool != string(toolapprovals.SourceTool) {
		t.Fatalf("approvalSourceTool = %q, want %q", approvalSourceTool, toolapprovals.SourceTool)
	}
}

// L4: a call the gateway would refuse at its dispatch gets no review of the tool's own: no box
// is routed for nothing, and a box that cannot route does not replace the policy's reason.
func TestADeniedShellCallIsNotReviewedByTheTool(t *testing.T) {
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	f.gw.SetPolicyStore(denyPolicies{})
	f.box.ResolveErr = errDockerDown
	a := f.agent(nil, nil)

	pauses, _ := a.pauseCalls(gateway.WithResponder(ownerCtx()), []llm.ToolCall{toolCall("G", "shell_exec", rmBuildArgs)})

	if len(pauses) != 0 || len(a.unparkable) != 0 {
		t.Fatalf("pauses = %+v, refusals = %+v; want the call left for the policy to refuse", pauses, a.unparkable)
	}
}
