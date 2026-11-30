package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

const rmPattern = `(?i)\brm\s+-rf\b`

// markerBox answers every wrapped command with the cwd marker in the directory it ran in, and
// every probe with exit 0, so the shell's tracking reads what a real box prints.
func markerBox() *fakeBox {
	return &fakeBox{respond: func(cmd string) usersandbox.ExecResult {
		return usersandbox.ExecResult{Stdout: []byte("ok\n" + cwdMarker + " /workspace\n")}
	}}
}

// ranCommands lists the commands the box ran as "<dir>: <command>", probes excluded.
func ranCommands(box *fakeBox) []string {
	box.mu.Lock()
	defer box.mu.Unlock()
	var out []string
	for _, req := range box.execs {
		if command, wrapped := strings.CutPrefix(req.Command, "{\n"); wrapped {
			command, _, _ = strings.Cut(command, "\n}\n")
			out = append(out, req.Dir+": "+command)
		}
	}
	return out
}

func reviewOf(t *testing.T, s *ShellExec, sessionID string, args map[string]any) CallReview {
	t.Helper()
	review, err := s.ReviewCall(ctxWith(t, sessionID, "call-review"), mustJSON(t, args))
	if err != nil {
		t.Fatalf("ReviewCall: %v", err)
	}
	return review
}

// acceptOf is the operator's accept of a reviewed call, as the prelude carries it.
func acceptOf(sessionID, callID string, review CallReview) ApprovedCall {
	return ApprovedCall{
		ConversationID: sessionID, ToolCallID: callID, ToolName: "shell_exec",
		Arguments: review.ExecuteArgs, Fingerprint: CallFingerprint(review.ExecuteArgs),
		Binding: review.Binding, RanNote: review.RanNote, Brief: approvaltext.Brief(review.Presentation),
	}
}

func executeAccepted(t *testing.T, s *ShellExec, accept ApprovedCall) (ToolResult, error) {
	t.Helper()
	ctx := WithApprovedCalls(ctxWith(t, accept.ConversationID, accept.ToolCallID), []ApprovedCall{accept})
	return s.Execute(ctx, accept.Arguments)
}

func executeArgs(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("ExecuteArgs %s: %v", raw, err)
	}
	return out
}

// The review never routes the box for a command it does not stop: a harmless command and a
// skills install (the host answers it) need nobody, even with the box unreachable.
func TestShellReviewSkipsInstallsAndHarmlessCommands(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	box := &fakeBox{resolveE: errors.New("dockerd down")}
	s := &ShellExec{Router: routerWith(box)}
	for _, command := range []string{"ls -la", "npx skills add owner/repo --skill rm -rf"} {
		if review := reviewOf(t, s, "sess-skip", map[string]any{"command": command}); review.Needed {
			t.Errorf("%q needs the operator: %+v", command, review)
		}
	}
	if len(box.execs) != 0 {
		t.Fatalf("the review ran %d command(s) in the box", len(box.execs))
	}
}

// What the operator reads is what will run: the command as normalized, the tracked box cwd the
// model did not name, and every other argument the model wrote.
func TestShellReviewPinsTheCommandAndTheTrackedCwd(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	s := &ShellExec{Router: routerWith(markerBox())}
	s.storeCwd(ctxWith(t, "sess-pin", "call-cd"), "/workspace/proj")

	review := reviewOf(t, s, "sess-pin", map[string]any{
		"command": "rm -rf build\r\n", "background": true, "timeout_ms": 5000, "env": map[string]string{"CI": "1"},
	})
	if !review.Needed {
		t.Fatal("a destructive command does not need the operator")
	}
	digest := ShellApprovalDigest("rm -rf build\n", "/workspace/proj")
	wantCard := approvaltext.Presentation{Key: approvaltext.ShellKey, Params: map[string]string{
		"cwd": "/workspace/proj", "command": "rm -rf build\n", "digest": digest,
		"env": "CI", "background": "true", "timeout_ms": "5000",
	}}
	if review.Presentation.Key != wantCard.Key || !maps.Equal(review.Presentation.Params, wantCard.Params) {
		t.Fatalf("card = %+v, want %+v", review.Presentation, wantCard)
	}
	options := "\nenv: CI\nbackground: true\ntimeout_ms: 5000"
	if review.Question != shellApprovalQuestion("rm -rf build\n", "/workspace/proj", digest)+options+
		"\nApproving covers this command text in this directory, and whatever that text points to when it runs." {
		t.Fatalf("question = %q", review.Question)
	}
	args := executeArgs(t, review.ExecuteArgs)
	if args["command"] != "rm -rf build\n" || args["cwd"] != "/workspace/proj" || args["background"] != true ||
		args["timeout_ms"] != float64(5000) || args["env"].(map[string]any)["CI"] != "1" {
		t.Fatalf("ExecuteArgs = %v, want the model's call with its command normalized and the tracked cwd", args)
	}
	if review.Binding != "tracked-cwd:/workspace/proj" || review.RanNote != "in /workspace/proj" {
		t.Fatalf("binding %q, ran note %q", review.Binding, review.RanNote)
	}
}

func TestShellReviewRefusesWhatItCannotShowOrRun(t *testing.T) {
	cases := map[string]struct {
		patterns string
		box      *fakeBox
		command  string
		want     string
	}{
		"an invalid pattern":        {patterns: "[", box: markerBox(), command: "rm -rf build", want: "AURA_SHELL_DESTRUCTIVE_PATTERNS"},
		"a box that cannot route":   {patterns: rmPattern, box: &fakeBox{resolveE: errors.New("dockerd down")}, command: "rm -rf build", want: "dockerd down"},
		"a card no surface renders": {patterns: rmPattern, box: markerBox(), command: "rm -rf " + strings.Repeat("b", 9000), want: "card"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", tc.patterns)
			s := &ShellExec{Router: routerWith(tc.box)}
			review, err := s.ReviewCall(ctxWith(t, "sess-refuse", "call-refuse"), mustJSON(t, map[string]string{"command": tc.command}))
			if err == nil || !strings.Contains(err.Error(), tc.want) || review.Needed {
				t.Fatalf("review = %+v, %v; want an error naming %q", review, err, tc.want)
			}
		})
	}
}

// A card whose environment names no surface can show is refused for those names, not for a long
// command or directory it does not have (FW1 surfaces review, m3).
func TestAnUnshowableEnvironmentIsNamedAsTheReason(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	env := map[string]string{}
	for i := range 40 {
		env[fmt.Sprintf("VARIABLE_WITH_A_LONG_NAME_%02d", i)] = "x"
	}
	s := &ShellExec{Router: routerWith(markerBox())}
	_, err := s.ReviewCall(ctxWith(t, "sess-env", "call-env"), mustJSON(t, map[string]any{"command": "rm -rf build", "env": env}))
	if err == nil || !strings.Contains(err.Error(), "environment variable names") {
		t.Fatalf("err = %v, want the refusal to name the environment variable names", err)
	}
}

// A NUL no card can show is named as the reason, not a length (FW1b wave-1 review, m-5): in an
// environment variable name, and in the command itself.
func TestANulOnTheShellCardIsNamedAsTheReason(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	s := &ShellExec{Router: routerWith(markerBox())}
	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"env name": {map[string]any{"command": "rm -rf build", "env": map[string]string{"A\x00B": "x"}},
			"an environment variable name it sets holds a NUL character: leave that variable out"},
		"command": {map[string]any{"command": "rm -rf build\x00"}, "the command or its directory holds a NUL character"},
	} {
		_, err := s.ReviewCall(ctxWith(t, "sess-nul", "call-nul"), mustJSON(t, tc.args))
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "too long") {
			t.Errorf("%s: err = %v, want the refusal to say %q", name, err, tc.want)
		}
	}
}

// A run with nobody to park for dispatches straight to Execute, which must also refuse while the
// pattern list cannot be read: nothing can tell whether the command is destructive.
func TestExecuteRunsNothingWithAnInvalidPatternList(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", "[")
	box := markerBox()
	s := &ShellExec{Router: routerWith(box)}
	_, err := s.Execute(ctxWith(t, "sess-invalid", "call-ls"), mustJSON(t, map[string]string{"command": "ls"}))
	if err == nil || !strings.Contains(err.Error(), "AURA_SHELL_DESTRUCTIVE_PATTERNS") {
		t.Fatalf("Execute = %v, want the invalid list named", err)
	}
	if ran := ranCommands(box); len(ran) != 0 {
		t.Fatalf("the box ran %v", ran)
	}
}

// The operator sees what else the call carries: the environment it sets, by name only (a value
// can be a secret), and a background run or a timeout of its own.
func TestTheShellCardNamesEnvKeysBackgroundAndTimeout(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	s := &ShellExec{Router: routerWith(markerBox())}
	review := reviewOf(t, s, "sess-env", map[string]any{
		"command": `rm -rf "$TARGET"`, "env": map[string]string{"TARGET": "s3cret", "A_TOKEN": "s3cret"},
		"background": true, "timeout_ms": 60000,
	})
	p := review.Presentation.Params
	if p["env"] != "A_TOKEN, TARGET" || p["background"] != "true" || p["timeout_ms"] != "60000" {
		t.Fatalf("card params = %v, want the env names, background and timeout", p)
	}
	for _, line := range []string{"\nenv: A_TOKEN, TARGET", "\nbackground: true", "\ntimeout_ms: 60000"} {
		if !strings.Contains(review.Question, line) {
			t.Fatalf("question = %q, want %q", review.Question, line)
		}
	}
	if shown := review.Question + fmt.Sprint(p); strings.Contains(shown, "s3cret") {
		t.Fatalf("the card shows an env value: %s", shown)
	}
	plain := reviewOf(t, s, "sess-env", map[string]any{"command": "rm -rf build"})
	if _, set := plain.Presentation.Params["env"]; set || strings.Contains(plain.Question, "env:") {
		t.Fatalf("a call without env shows one: %+v", plain)
	}
}

// A destructive command runs only on the operator's accept of exactly that call.
func TestUnauthorizedDestructiveCallsAreRefused(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	box := markerBox()
	s := &ShellExec{Router: routerWith(box), Background: NewBackgroundShells(routerWith(box))}
	review := reviewOf(t, s, "sess-unauth", map[string]any{"command": "rm -rf build", "cwd": "/workspace/out"})
	accept := acceptOf("sess-unauth", "call-rm", review)
	other := acceptOf("sess-unauth", "call-rm", review)
	other.Fingerprint = CallFingerprint(json.RawMessage(`{"command":"rm -rf other"}`))

	for name, run := range map[string]func() (ToolResult, error){
		"no accept": func() (ToolResult, error) {
			return s.Execute(ctxWith(t, "sess-unauth", "call-rm"), review.ExecuteArgs)
		},
		"no accept, in the background": func() (ToolResult, error) {
			return s.Execute(ctxWith(t, "sess-unauth", "call-rm"), mustJSON(t, map[string]any{"command": "rm -rf build", "background": true}))
		},
		"an accept of other arguments": func() (ToolResult, error) { return executeAccepted(t, s, other) },
		"an accept read by a delegated dispatch": func() (ToolResult, error) {
			ctx := WithDelegatedDispatch(WithApprovedCalls(ctxWith(t, "sess-unauth", "call-rm"), []ApprovedCall{accept}))
			return s.Execute(ctx, review.ExecuteArgs)
		},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := run()
			if _, ok := errors.AsType[*OperatorRequiredError](err); !ok {
				t.Fatalf("Execute = %+v, %v; want the operator-required refusal", res, err)
			}
		})
	}
	if ran := ranCommands(box); len(ran) != 0 {
		t.Fatalf("the box ran %v", ran)
	}
}

func TestOperatorRequiredErrorTellsTheModelNotToRetry(t *testing.T) {
	err := RequireApproval(ctxWith(t, "sess-text", "call-text"), "shell_exec", json.RawMessage(`{"command":"rm -rf /"}`), "`rm -rf /` in /workspace")
	want := "shell_exec `rm -rf /` in /workspace needs the operator's approval and the operator is not in this run: it was not run. Do not retry it; tell the operator what you would do."
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

func TestAuthorizedDestructiveCommandRunsInItsPinnedCwd(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	box := markerBox()
	s := &ShellExec{Router: routerWith(box)}
	s.storeCwd(ctxWith(t, "sess-run", "call-cd"), "/workspace/proj")
	res, err := executeAccepted(t, s, acceptOf("sess-run", "call-rm", reviewOf(t, s, "sess-run", map[string]any{"command": "rm -rf build"})))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if ran := ranCommands(box); len(ran) != 1 || ran[0] != "/workspace/proj: rm -rf build" || res.Meta == nil {
		t.Fatalf("ran %v, result %+v; want the command once in its pinned cwd", ran, res)
	}
}

// N3: a cd that ran after the review moves the shell away from the directory the operator
// approved, so the accept refuses instead of running there, and names both directories.
func TestCdAfterAParkedShellCallRefusesTheAccept(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	box := markerBox()
	s := &ShellExec{Router: routerWith(box)}
	s.storeCwd(ctxWith(t, "sess-moved", "call-cd"), "/workspace/proj")
	accept := acceptOf("sess-moved", "call-rm", reviewOf(t, s, "sess-moved", map[string]any{"command": "rm -rf build"}))
	s.storeCwd(ctxWith(t, "sess-moved", "call-cd-2"), "/workspace/other")

	_, err := executeAccepted(t, s, accept)
	want := "`rm -rf build` was approved for /workspace/proj but the shell is now in /workspace/other: it was not run. Call it again if it is still needed."
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	if ran := ranCommands(box); len(ran) != 0 {
		t.Fatalf("the box ran %v", ran)
	}
}

// N3, restart: the tracked map is in memory, so a restart empties it, and a cd that ran before
// the restart is invisible. An empty tracked cwd is a difference.
func TestEmptyTrackedCwdAtExecutionRefusesABoundCall(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	box := markerBox()
	reviewer := &ShellExec{Router: routerWith(box)}
	reviewer.storeCwd(ctxWith(t, "sess-restart", "call-cd"), "/workspace/proj")
	accept := acceptOf("sess-restart", "call-rm", reviewOf(t, reviewer, "sess-restart", map[string]any{"command": "rm -rf build"}))

	restarted := &ShellExec{Router: routerWith(box)}
	_, err := executeAccepted(t, restarted, accept)
	want := "`rm -rf build` was approved for /workspace/proj, but the shell's working directory was reset since: it was not run. Call it again if it is still needed."
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	if ran := ranCommands(box); len(ran) != 0 {
		t.Fatalf("the box ran %v", ran)
	}
}

// goneDirBox is a box whose every directory is gone: the daemon refuses to chdir into one, and
// the probe finds none.
type goneDirBox struct{ fakeBox }

func (b *goneDirBox) Exec(_ context.Context, _ usersandbox.BoxHandle, req usersandbox.ExecRequest) (usersandbox.ExecResult, error) {
	if strings.HasPrefix(req.Command, "[ -d ") {
		return usersandbox.ExecResult{ExitCode: 1}, nil
	}
	return usersandbox.ExecResult{}, errors.New("OCI runtime exec failed: chdir to cwd")
}

// AD-L7: the pinned directory is gone by the accept. The box refuses to enter it, and the
// model reads the directory its card named.
func TestAPinnedCwdThatIsGoneIsRefused(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	box := &goneDirBox{}
	s := &ShellExec{Router: routerWith(box)}
	review := reviewOf(t, s, "sess-gone", map[string]any{"command": "rm -rf build", "cwd": "/workspace/gone"})
	_, err := executeAccepted(t, s, acceptOf("sess-gone", "call-rm", review))
	if err == nil || !strings.Contains(err.Error(), `"/workspace/gone" is not a directory`) {
		t.Fatalf("err = %v, want the missing cwd named", err)
	}
}

// A tracked directory that is gone is the shell's, not the model's: the model is told so, and the
// tracking is reset so the next call does not pin the dead directory again.
func TestATrackedPinThatIsGoneResetsTheTracking(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	s := &ShellExec{Router: routerWith(&goneDirBox{})}
	s.storeCwd(ctxWith(t, "sess-tracked", "call-cd"), "/workspace/gone")
	review := reviewOf(t, s, "sess-tracked", map[string]any{"command": "rm -rf build"})
	_, err := executeAccepted(t, s, acceptOf("sess-tracked", "call-rm", review))
	if err == nil || !strings.Contains(err.Error(), "this session had cd'd into, no longer exists") {
		t.Fatalf("err = %v, want the tracked directory reported gone", err)
	}
	if got := s.trackedCwd(ctxWith(t, "sess-tracked", "call-next")); got != "" {
		t.Fatalf("tracked = %q after the refusal, want it reset", got)
	}
}

// A cwd the model wrote is the one the operator approves: no binding, so a later cd does not
// refuse it.
func TestAnExplicitCwdHasNoBinding(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	box := markerBox()
	s := &ShellExec{Router: routerWith(box)}
	review := reviewOf(t, s, "sess-explicit", map[string]any{"command": "rm -rf build", "cwd": "/workspace/out"})
	if review.Binding != "" || executeArgs(t, review.ExecuteArgs)["cwd"] != "/workspace/out" {
		t.Fatalf("review = %+v, want the model's cwd and no binding", review)
	}
	s.storeCwd(ctxWith(t, "sess-explicit", "call-cd"), "/workspace/elsewhere")
	if _, err := executeAccepted(t, s, acceptOf("sess-explicit", "call-rm", review)); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if ran := ranCommands(box); len(ran) != 1 || ran[0] != "/workspace/out: rm -rf build" {
		t.Fatalf("ran %v, want the command in the model's cwd", ran)
	}
}

// Ruling T12-C1: before the conversation's first shell call, or after a restart, nothing is
// tracked. The card and the executed call name the box's starting directory, and the call is
// bound to "nothing tracked": it runs while that still holds, and refuses once a cd moved the
// shell.
func TestAReviewWithNothingTrackedBindsTheStartingDirectory(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	box := markerBox()
	s := &ShellExec{Router: routerWith(box)}
	review := reviewOf(t, s, "sess-fresh", map[string]any{"command": "rm -rf build"})
	if executeArgs(t, review.ExecuteArgs)["cwd"] != "/workspace" || review.Binding != "tracked-cwd:" ||
		review.RanNote != "in /workspace" || review.Presentation.Params["cwd"] != "/workspace" {
		t.Fatalf("review = %+v, want the starting directory shown and run, bound to nothing tracked", review)
	}
	accept := acceptOf("sess-fresh", "call-rm", review)

	moved := &ShellExec{Router: routerWith(box)}
	moved.storeCwd(ctxWith(t, "sess-fresh", "call-cd"), "/workspace/proj")
	_, err := executeAccepted(t, moved, accept)
	want := "`rm -rf build` was approved for /workspace but the shell is now in /workspace/proj: it was not run. Call it again if it is still needed."
	if err == nil || err.Error() != want {
		t.Fatalf("after a cd: err = %v, want %q", err, want)
	}
	if ran := ranCommands(box); len(ran) != 0 {
		t.Fatalf("the box ran %v after a cd", ran)
	}

	if _, err := executeAccepted(t, s, accept); err != nil {
		t.Fatalf("with nothing tracked: %v", err)
	}
	if ran := ranCommands(box); len(ran) != 1 || ran[0] != "/workspace: rm -rf build" {
		t.Fatalf("the box ran %v, want the rm once in the starting directory", ran)
	}
}

func TestShellApprovalDigestDoesNotTrimInputs(t *testing.T) {
	if ShellApprovalDigest("echo trim", "") == ShellApprovalDigest(" echo trim", "") {
		t.Fatal("command leading space must affect digest")
	}
	if ShellApprovalDigest("echo trim", "cwd") == ShellApprovalDigest("echo trim", " cwd") {
		t.Fatal("cwd leading space must affect digest")
	}
}
