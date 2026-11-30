package tools

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// B-10: the destructive-shell gate is an ADVISORY guardrail that must be ON by
// default. With AURA_SHELL_DESTRUCTIVE_PATTERNS UNSET, a device wipe must still
// need the operator — the operator did not have to opt in. Unaccepted, it is
// refused and never reaches the box.
func TestDestructiveShellDefaultOnFlagsDeviceWipe(t *testing.T) {
	os.Unsetenv("AURA_SHELL_DESTRUCTIVE_PATTERNS")
	be := &fakeBoxBackend{}
	tool := &ShellExec{Router: newStrictBoxRouter(be)}
	ctx := ctxWith(t, "sess-default-gate", "call-default-gate")
	raw := json.RawMessage(`{"command":"dd if=/dev/zero of=/dev/sda"}`)

	if review, err := tool.ReviewCall(ctx, raw); err != nil || !review.Needed {
		t.Fatalf("review = %+v, %v; the default gate must flag a device wipe without opt-in", review, err)
	}
	_, err := tool.Execute(ctx, raw)
	if _, refused := errors.AsType[*OperatorRequiredError](err); !refused {
		t.Fatalf("unaccepted Execute = %v, want the operator-required refusal", err)
	}
	if len(be.execCalls) != 0 {
		t.Fatalf("the refused command reached the box: %+v", be.execCalls)
	}
}

// The operator removed the rm rule (prd.md §5, 2026-11-30): the box is the containment, so an rm
// on any target is reviewed by nobody and runs in the box.
func TestDestructiveShellDefaultLetsRmRunInTheBox(t *testing.T) {
	os.Unsetenv("AURA_SHELL_DESTRUCTIVE_PATTERNS")
	for _, command := range []string{"rm -rf /workspace/documents", `rm -rf "Copy (2)" /`} {
		be := &fakeBoxBackend{execResult: usersandbox.ExecResult{Stdout: []byte("\n__AURA_CWD__ /workspace\n")}}
		tool := &ShellExec{Router: newStrictBoxRouter(be)}
		ctx := ctxWith(t, "sess-rm", "call-rm")
		raw := mustJSON(t, map[string]any{"command": command})

		if review, err := tool.ReviewCall(ctx, raw); err != nil || review.Needed {
			t.Fatalf("%q: review = %+v, %v; want no card", command, review, err)
		}
		if _, err := tool.Execute(ctx, raw); err != nil {
			t.Fatalf("%q: unaccepted Execute = %v, want it run", command, err)
		}
		if len(be.execCalls) != 1 {
			t.Fatalf("%q: box execs = %d, want the command run once", command, len(be.execCalls))
		}
	}
}

// The default conservative set when unset: device wipes and the fork bomb match, rm does not.
func TestDestructiveShellDefaultPatternsCoverConservativeSet(t *testing.T) {
	os.Unsetenv("AURA_SHELL_DESTRUCTIVE_PATTERNS")
	destructive := []string{
		"mkfs.ext4 /dev/sda1",
		"sudo mkfs -t xfs /dev/nvme0n1",
		"dd if=/dev/zero of=/dev/sda",
		"dd if=/tmp/image.iso of=/dev/sdb",
		":(){ :|:& };:",
		"echo x > /dev/sda",
		"cat /tmp/payload > /dev/nvme0n1",
	}
	for _, cmd := range destructive {
		ok, err := destructiveShellMatch(cmd)
		if err != nil {
			t.Fatalf("destructiveShellMatch(%q): %v", cmd, err)
		}
		if !ok {
			t.Errorf("default conservative set should flag %q", cmd)
		}
	}

	notGated := []string{
		"ls -la",
		"go test ./...",
		"git status",
		"python3 build.py",
		"dd if=/dev/zero of=/tmp/blank.img bs=1M count=1",
		"echo x > /tmp/sda",
		// rm on any target runs with no card (prd.md §5, 2026-11-30). These rows were the rm
		// rule's destructive rows until then.
		"rm -rf /",
		"rm -fr /usr",
		"sudo rm -rf /var",
		"rm -rf /*",
		"rm -rf /$TARGET",
		`rm -rf "/workspace/documents"`,
		"rm -rf -- /",
		"rm --recursive --force /",
		"rm -rf build /workspace/documents",
		"rm -rf $HOME",
		"rm -rf ~/",
		`sh -c "rm -rf /"`,
		"/bin/rm -rf /",
		"ls\nrm -rf /",
		"rm / -rf",
		`rm -rf "a #b" /`,
		`rm -rf "Copy (2)" /workspace/documents`,
		"rm -rf build",
		"rm /tmp/one-file.txt",
		`docker run --rm -v "$PWD":/app img pip install -r /app/requirements.txt`,
	}
	for _, cmd := range notGated {
		ok, err := destructiveShellMatch(cmd)
		if err != nil {
			t.Fatalf("destructiveShellMatch(%q): %v", cmd, err)
		}
		if ok {
			t.Errorf("default conservative set must not flag %q", cmd)
		}
	}
}

// The gate stays advisory + overridable: an explicit off value disables it,
// and an explicit custom set replaces the default (no merge surprises).
func TestDestructiveShellDefaultIsOverridable(t *testing.T) {
	const wipe = "mkfs.ext4 /dev/sda1"
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", "off")
	if ok, err := destructiveShellMatch(wipe); err != nil || ok {
		t.Fatalf(`explicit "off" must disable the gate: ok=%v err=%v`, ok, err)
	}

	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", `(?i)\bcustom-danger\b`)
	if ok, err := destructiveShellMatch(wipe); err != nil || ok {
		t.Fatalf("an explicit custom set must replace the default, not merge: ok=%v err=%v", ok, err)
	}
	if ok, err := destructiveShellMatch("run custom-danger now"); err != nil || !ok {
		t.Fatalf("explicit custom set must match its own pattern: ok=%v err=%v", ok, err)
	}
}

// TestDestructiveShellPatterns is the D-12 / PROF-02 truth table for the advisory
// destructive-shell gate. The load-bearing fix: UNSET or EMPTY (incl.
// whitespace-only, which TrimSpace collapses to empty) falls back to the built-in
// defaults so the gate stays ACTIVE. Copying .env.example, whose
// AURA_SHELL_DESTRUCTIVE_PATTERNS line is commented out, therefore never disables
// the gate by accident (success criterion #2). Only an explicit, case-insensitive
// "off" opts out; any other non-empty value REPLACES the default set.
func TestDestructiveShellPatterns(t *testing.T) {
	const (
		env  = "AURA_SHELL_DESTRUCTIVE_PATTERNS"
		wipe = "dd if=/dev/zero of=/dev/sda"
	)
	cases := []struct {
		name      string
		value     string
		set       bool
		probe     string
		wantMatch bool
	}{
		{name: "unset_copied_sample", set: false, probe: wipe, wantMatch: true},
		{name: "empty", value: "", set: true, probe: wipe, wantMatch: true},
		{name: "whitespace", value: "   ", set: true, probe: wipe, wantMatch: true},
		{name: "off_lower", value: "off", set: true, probe: wipe, wantMatch: false},
		{name: "off_upper", value: "OFF", set: true, probe: wipe, wantMatch: false},
		{name: "off_mixed", value: "Off", set: true, probe: wipe, wantMatch: false},
		{name: "custom_matches_own", value: `rm -rf /tmp/x,mkfs`, set: true, probe: "rm -rf /tmp/x", wantMatch: true},
		{name: "custom_replaces_default", value: `rm -rf /tmp/x,mkfs`, set: true, probe: wipe, wantMatch: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.set {
				t.Setenv(env, tc.value)
			} else {
				os.Unsetenv(env)
			}
			ok, err := destructiveShellMatch(tc.probe)
			if err != nil {
				t.Fatalf("destructiveShellMatch(%q): %v", tc.probe, err)
			}
			if ok != tc.wantMatch {
				t.Errorf("env set=%v value=%q: destructiveShellMatch(%q) = %v, want gate active=%v",
					tc.set, tc.value, tc.probe, ok, tc.wantMatch)
			}
		})
	}
}
