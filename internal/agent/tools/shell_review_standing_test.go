package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

// An "always" on a shell command covers that command text in that directory: another text or
// another directory asks again.

type standingStub map[string]bool

func (s standingStub) StandingApproval(_ context.Context, tool, action string) bool {
	return tool == "shell_exec" && s[action]
}

func TestAStandingApprovalRunsThatCommandThereAndNothingElse(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	box := markerBox()
	s := &ShellExec{Router: routerWith(box), Standing: standingStub{shellStandingAction("rm -rf build", "/workspace/out"): true}}
	run := func(command, cwd string) error {
		_, err := s.Execute(ctxWith(t, "sess-standing", "call-rm"), mustJSON(t, map[string]any{"command": command, "cwd": cwd}))
		return err
	}

	if err := run("rm -rf build", "/workspace/out"); err != nil {
		t.Fatalf("the granted command: %v", err)
	}
	for name, err := range map[string]error{
		"another command":   run("rm -rf docs", "/workspace/out"),
		"another directory": run("rm -rf build", "/workspace/other"),
		"an extra command":  run("rm -rf build && rm -rf docs", "/workspace/out"),
	} {
		if _, ok := errors.AsType[*OperatorRequiredError](err); !ok {
			t.Errorf("%s: err = %v, want the operator-required refusal", name, err)
		}
	}
	if ran := ranCommands(box); len(ran) != 1 || ran[0] != "/workspace/out: rm -rf build" {
		t.Fatalf("the box ran %v, want only the granted command", ran)
	}
}

func TestShellReviewOffersTheStandingSubjectAndSkipsAGrantedCommand(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	s := &ShellExec{Router: routerWith(markerBox())}
	call := map[string]any{"command": "rm -rf build", "cwd": "/workspace/out"}

	if review := reviewOf(t, s, "sess-offer", call); review.StandingAction != "" {
		t.Fatalf("a shell that reads no grants offered one: %+v", review)
	}
	s.Standing = standingStub{}
	review := reviewOf(t, s, "sess-offer", call)
	want := shellStandingAction("rm -rf build", "/workspace/out")
	if !review.Needed || review.StandingAction != want {
		t.Fatalf("review = %+v, want a card whose standing subject is %q", review, want)
	}

	s.Standing = standingStub{want: true}
	if review := reviewOf(t, s, "sess-offer", call); review.Needed {
		t.Fatalf("a granted command still parked: %+v", review)
	}
}

const rightToLeftOverride = string(rune(0x202E))

// The environment can move the target of the same text, so a call that sets one has no
// standing subject: it neither offers "always" nor spends one.
func TestACommandThatSetsAnEnvironmentHasNoStandingApproval(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	box := markerBox()
	s := &ShellExec{Router: routerWith(box), Standing: standingStub{shellStandingAction("rm -rf $DIR", "/workspace/out"): true}}
	call := map[string]any{"command": "rm -rf $DIR", "cwd": "/workspace/out", "env": map[string]string{"DIR": "/workspace/documents"}}

	review := reviewOf(t, s, "sess-env", call)
	if !review.Needed || review.StandingAction != "" {
		t.Fatalf("review = %+v, want a card that offers no standing subject", review)
	}
	_, err := s.Execute(ctxWith(t, "sess-env", "call-rm"), mustJSON(t, call))
	if _, ok := errors.AsType[*OperatorRequiredError](err); !ok {
		t.Fatalf("err = %v, want the operator-required refusal", err)
	}
	if ran := ranCommands(box); len(ran) != 0 {
		t.Fatalf("the box ran %v", ran)
	}
}

// The subject is read by the person who revokes it and must stay exact, short and clean.
func TestShellStandingActionIsBoundedExactAndRedacted(t *testing.T) {
	long := "rm -rf /workspace/" + strings.Repeat("a", 300)
	one := shellStandingAction(long+"/one", "/workspace/"+strings.Repeat("d", 90))
	two := shellStandingAction(long+"/two", "/workspace/"+strings.Repeat("d", 90))
	if utf8.RuneCountInString(one) > 120 || one == two {
		t.Fatalf("subjects %q and %q: want at most 120 runes and different", one, two)
	}
	shown := shellStandingAction("rm -rf /tmp/x\n# token=supersecretvalue1234"+rightToLeftOverride, "/workspace")
	if strings.ContainsAny(shown, "\n"+rightToLeftOverride) || strings.Contains(shown, "supersecretvalue1234") {
		t.Fatalf("subject %q kept a newline, a direction override or a secret", shown)
	}
	if !strings.HasPrefix(shellStandingAction("rm -rf build", "/workspace/out"), "rm -rf build in /workspace/out #") {
		t.Fatal("the subject does not say the command and where it runs")
	}
}

// The digest pins a lexical directory, and the box resolves `..` through symlinks: an "always"
// for /workspace/out must not run in /workspace/out/x/.., which may be another directory, and a
// directory that is not in its clean form offers none.
func TestAStandingApprovalNeedsADirectoryInItsCleanForm(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", rmPattern)
	box := markerBox()
	s := &ShellExec{Router: routerWith(box), Standing: standingStub{shellStandingAction("rm -rf build", "/workspace/out"): true}}
	for _, cwd := range []string{"/workspace/out/x/..", "/workspace/out/", "/workspace//out", "/workspace/./out"} {
		call := map[string]any{"command": "rm -rf build", "cwd": cwd}
		if review := reviewOf(t, s, "sess-clean", call); !review.Needed || review.StandingAction != "" {
			t.Errorf("%s: review = %+v, want a card that offers no standing subject", cwd, review)
		}
		_, err := s.Execute(ctxWith(t, "sess-clean", "call-rm"), mustJSON(t, call))
		if _, ok := errors.AsType[*OperatorRequiredError](err); !ok {
			t.Errorf("%s: err = %v, want the operator-required refusal", cwd, err)
		}
	}
	if ran := ranCommands(box); len(ran) != 0 {
		t.Fatalf("the box ran %v", ran)
	}
}
