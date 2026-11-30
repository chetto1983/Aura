package tools

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

// B-10: the destructive-shell gate is an ADVISORY guardrail that must be ON by
// default. With AURA_SHELL_DESTRUCTIVE_PATTERNS UNSET, a clearly-destructive
// command (rm -rf /) must still need the operator — the operator did not have to
// opt in. Unaccepted, it is refused and never reaches the box. (It is advisory, not
// a security boundary: a determined model can phrase around it; the real boundary
// is the host/sandbox policy.)
func TestDestructiveShellDefaultOnFlagsRmRf(t *testing.T) {
	os.Unsetenv("AURA_SHELL_DESTRUCTIVE_PATTERNS")
	be := &fakeBoxBackend{}
	tool := &ShellExec{Router: newStrictBoxRouter(be)}
	ctx := ctxWith(t, "sess-default-gate", "call-default-gate")
	raw := json.RawMessage(`{"command":"rm -rf /"}`)

	if review, err := tool.ReviewCall(ctx, raw); err != nil || !review.Needed {
		t.Fatalf("review = %+v, %v; the default gate must flag a clearly-destructive command without opt-in", review, err)
	}
	_, err := tool.Execute(ctx, raw)
	if _, refused := errors.AsType[*OperatorRequiredError](err); !refused {
		t.Fatalf("unaccepted Execute = %v, want the operator-required refusal", err)
	}
	if len(be.execCalls) != 0 {
		t.Fatalf("the refused command reached the box: %+v", be.execCalls)
	}
}

// The default gate matches the conservative built-in set when unset.
func TestDestructiveShellDefaultPatternsCoverConservativeSet(t *testing.T) {
	os.Unsetenv("AURA_SHELL_DESTRUCTIVE_PATTERNS")
	destructive := []string{
		"rm -rf /",
		"rm -fr /usr",
		"sudo rm -rf /var",
		// A glob, a variable or a quote after the slash ran with no card (spike 2026-11-29).
		"rm -rf /*",
		"rm -rf /$TARGET",
		"rm -rf /.cache",
		`rm -rf "/workspace/documents"`,
		"rm -rf '/'",
		// Forms the peer review ran with no card (2026-11-29, I3): an end of options, more
		// options, long options, an absolute target that is not first, and the home directory.
		"rm -rf -- /",
		"rm -rf -- /*",
		"rm -rf -v /",
		"rm -fr -v /",
		"rm -rf --verbose /",
		"rm -rf --one-file-system /workspace",
		"rm --recursive --force /",
		"rm --force -r /",
		"rm -rf build /workspace/documents",
		"rm -rf ./x /workspace",
		"rm -rf $HOME",
		`rm -rf "$HOME"`,
		"rm -rf ${HOME}/",
		"rm -rf ~",
		"rm -rf ~/",
		// The command in any position a shell runs one (rereview-fw2a m1: narrowing the matcher
		// must not lose these).
		`sh -c "rm -rf /"`,
		"/bin/rm -rf /",
		`\rm -rf /`,
		"env X=1 rm -rf /",
		"ls\nrm -rf /",
		"(rm -rf /)",
		// Spellings of / the matcher missed (rereview-fw2a m3), and an option after the target.
		"rm -rf ''/",
		`rm -rf ""/`,
		"rm -rf $'/'",
		`rm -rf \/`,
		"rm / -rf",
		"rm /tmp/x -rf",
		"rm /workspace/documents --recursive",
		"rm -v / --force",
		// A # inside quotes is literal, so it begins no comment (FW1b wave-1 review, I-1).
		`rm -rf "a #b" /`,
		`rm "x #y" -rf ~`,
		"rm -rf 'old #1' /workspace/documents",
		`rm -rf a' #'b /`,
		`bash -c 'rm -rf "x #y" /'`,
		// A quote that never closes still counts its words, as before quotes were read.
		`rm -rf "a /`,
		// A quoted # in the target word itself, with the option after it.
		`rm "/x #y" -rf`,
		`rm ~/"a #b" -rf`,
		"mkfs.ext4 /dev/sda1",
		"dd if=/dev/zero of=/dev/sda",
		":(){ :|:& };:",
		"echo x > /dev/sda",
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

	benign := []string{
		"ls -la",
		"go test ./...",
		"rm /tmp/one-file.txt",
		"rm -rf build",
		"rm -rf ./dist",
		`rm -rf "node_modules"`,
		"git status",
		"python3 build.py",
		// Only a target of the rm itself counts: not a path below a relative one, nor one in
		// the next command, a pipe or a redirect.
		"rm -rf build/sub",
		"rm -rf -- build",
		"rm -rf build && ls /tmp",
		"rm -rf build; cat /etc/hosts",
		"rm -rf build | tee /tmp/log",
		"rm -rf build > /tmp/log",
		"rm -rf build\nls /tmp",
		"rm -rf build~",
		"rm -v /tmp/one-file.txt",
		// rm after a dash is an option, and a word starting with # begins a comment
		// (rereview-fw2a m1).
		`docker run --rm -v "$PWD":/app img pip install -r /app/requirements.txt`,
		"podman run --rm -it -v /data:/data img",
		"rm -rf build # see /docs",
		"rm build # -rf /",
		"rm -rf #x /",
		"rm -rf 'a b' #c /",
		"foo-rm -rf /",
		// A quoted word never reaches into the next command (29a91bd77's words did).
		`rm -rf "build" && cp -r "dist" /workspace/out`,
		`rm -f "$tmp"; mv "$new" /etc/x.conf`,
		`rm -f "a"; echo "b" /`,
		`rm -rf "build" | tee "/tmp/log"`,
		"rm /tmp/one-file.txt -v",
		"rm -rf build && ls -f /tmp",
		"rm /tmp/a.txt | grep -r x",
	}
	for _, cmd := range benign {
		ok, err := destructiveShellMatch(cmd)
		if err != nil {
			t.Fatalf("destructiveShellMatch(%q): %v", cmd, err)
		}
		if ok {
			t.Errorf("default conservative set must not flag benign %q (would break legit commands)", cmd)
		}
	}
}

// The gate stays advisory + overridable: an explicit empty/off value disables it,
// and an explicit custom set replaces the default (no merge surprises).
func TestDestructiveShellDefaultIsOverridable(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", "off")
	if ok, err := destructiveShellMatch("rm -rf /"); err != nil || ok {
		t.Fatalf(`explicit "off" must disable the gate: ok=%v err=%v`, ok, err)
	}

	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", `(?i)\bcustom-danger\b`)
	if ok, err := destructiveShellMatch("rm -rf /"); err != nil || ok {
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
	const env = "AURA_SHELL_DESTRUCTIVE_PATTERNS"
	cases := []struct {
		name      string
		value     string
		set       bool
		probe     string
		wantMatch bool
	}{
		{name: "unset_copied_sample", set: false, probe: "rm -rf /", wantMatch: true},
		{name: "empty", value: "", set: true, probe: "rm -rf /", wantMatch: true},
		{name: "whitespace", value: "   ", set: true, probe: "rm -rf /", wantMatch: true},
		{name: "off_lower", value: "off", set: true, probe: "rm -rf /", wantMatch: false},
		{name: "off_upper", value: "OFF", set: true, probe: "rm -rf /", wantMatch: false},
		{name: "off_mixed", value: "Off", set: true, probe: "rm -rf /", wantMatch: false},
		{name: "custom_matches_own", value: `rm -rf /tmp/x,mkfs`, set: true, probe: "rm -rf /tmp/x", wantMatch: true},
		{name: "custom_replaces_default", value: `rm -rf /tmp/x,mkfs`, set: true, probe: "rm -rf /", wantMatch: false},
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
