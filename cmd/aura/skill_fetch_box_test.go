package main

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// fakeSkillBox is a box backend that records every exec and serves a canned
// staged-tree tar on copy-out, so the transport is proven without a dockerd.
type fakeSkillBox struct {
	resolvedIdentity string
	commands         []string
	envs             [][]string
	copyPath         string
	tarball          []byte
	execExit         int
	cancelOnFind     context.CancelFunc
	cleanupCtxErr    error
	cleanupDeadline  bool
}

func (b *fakeSkillBox) Resolve(_ context.Context, spec usersandbox.SandboxSpec) (usersandbox.BoxHandle, error) {
	b.resolvedIdentity = spec.IdentityID
	return usersandbox.BoxHandle{ContainerID: "box-" + spec.IdentityID, IdentityID: spec.IdentityID}, nil
}

func (b *fakeSkillBox) Exec(ctx context.Context, _ usersandbox.BoxHandle, req usersandbox.ExecRequest) (usersandbox.ExecResult, error) {
	b.commands = append(b.commands, req.Command)
	b.envs = append(b.envs, req.Env)
	if strings.Contains(req.Command, "rm -rf --") {
		b.cleanupCtxErr = ctx.Err()
		_, b.cleanupDeadline = ctx.Deadline()
	}
	if strings.Contains(req.Command, "npx skills find") && b.cancelOnFind != nil {
		b.cancelOnFind()
	}
	if strings.Contains(req.Command, "npx skills add") && b.execExit != 0 {
		return usersandbox.ExecResult{Stderr: []byte("boom"), ExitCode: b.execExit}, nil
	}
	return usersandbox.ExecResult{Stdout: []byte("ok")}, nil
}

func (b *fakeSkillBox) Suspend(context.Context, usersandbox.BoxHandle) error { return nil }
func (b *fakeSkillBox) Resume(context.Context, usersandbox.BoxHandle) error  { return nil }
func (b *fakeSkillBox) Stop(context.Context, usersandbox.BoxHandle) error    { return nil }

func (b *fakeSkillBox) CopyArtifactsOut(_ context.Context, _ usersandbox.BoxHandle, boxPath string) (io.ReadCloser, error) {
	b.copyPath = boxPath
	return io.NopCloser(bytes.NewReader(b.tarball)), nil
}

func skillTreeTar(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, body := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSkillBoxFetchRunsInIdentityBoxAndStagesTree(t *testing.T) {
	t.Parallel()
	be := &fakeSkillBox{tarball: skillTreeTar(t, map[string]string{
		"skills/demo/SKILL.md":       "---\nname: demo\n---\nbody",
		"skills/demo/scripts/run.sh": "#!/bin/sh\ntrue\n",
	})}
	transport := skillBoxTransport{router: usersandbox.NewSandboxRouter(be, config.SandboxConfig{Image: "box:test"})}
	work := t.TempDir()
	// A source with a quote must reach the box shell as one quoted argument.
	if err := transport.fetch(t.Context(), "identity-1", "owner/repo'; rm -rf /workspace; echo '", work); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if be.resolvedIdentity != "identity-1" {
		t.Fatalf("resolved box identity = %q, want identity-1", be.resolvedIdentity)
	}
	joined := strings.Join(be.commands, "\n")
	if !strings.Contains(joined, "npx skills add 'owner/repo'\\''; rm -rf /workspace; echo '\\''' --copy -y") {
		t.Fatalf("add command not shell-quoted as one argument:\n%s", joined)
	}
	if !strings.Contains(joined, "rm -rf -- '/workspace/.aura-skill-install-") {
		t.Fatalf("box work dir not cleaned up:\n%s", joined)
	}
	if !strings.HasSuffix(be.copyPath, "/.claude/skills") {
		t.Fatalf("copy-out path = %q, want the staged .claude/skills", be.copyPath)
	}
	staged, err := os.ReadFile(filepath.Join(work, ".claude", "skills", "demo", "SKILL.md"))
	if err != nil || !strings.Contains(string(staged), "name: demo") {
		t.Fatalf("staged SKILL.md = %q, %v", staged, err)
	}
	for _, env := range be.envs {
		if len(env) > 0 && !slices.Contains(env, "GIT_TERMINAL_PROMPT=0") {
			t.Fatalf("box exec env lost GIT_TERMINAL_PROMPT=0: %v", env)
		}
	}
}

func TestSkillBoxFetchFailsClosedWithoutRouter(t *testing.T) {
	t.Parallel()
	transport := skillBoxTransport{}
	if err := transport.fetch(t.Context(), "identity-1", "owner/repo", t.TempDir()); err == nil {
		t.Fatal("fetch without a sandbox router must refuse, never fall back to the host")
	}
	if _, err := transport.find(t.Context(), "identity-1", "docx"); err == nil {
		t.Fatal("find without a sandbox router must refuse, never fall back to the host")
	}
}

func TestSkillBoxFetchSurfacesBoxFailureAndCleansUp(t *testing.T) {
	t.Parallel()
	be := &fakeSkillBox{execExit: 3}
	transport := skillBoxTransport{router: usersandbox.NewSandboxRouter(be, config.SandboxConfig{Image: "box:test"})}
	err := transport.fetch(t.Context(), "identity-1", "owner/repo", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "exit 3") {
		t.Fatalf("fetch error = %v, want the box exit surfaced", err)
	}
	if !strings.Contains(strings.Join(be.commands, "\n"), "rm -rf -- '/workspace/.aura-skill-install-") {
		t.Fatal("box work dir must be cleaned up on failure too")
	}
}

func TestExtractSkillTreeRefusesHostileEntries(t *testing.T) {
	t.Parallel()
	cases := map[string][]byte{
		"traversal": skillTreeTar(t, map[string]string{"skills/../../escape.txt": "x"}),
		"root symlink": func() []byte {
			var buf bytes.Buffer
			tw := tar.NewWriter(&buf)
			_ = tw.WriteHeader(&tar.Header{Name: "skills", Mode: 0o777, Typeflag: tar.TypeSymlink, Linkname: "/etc"})
			_ = tw.Close()
			return buf.Bytes()
		}(),
		"symlink": func() []byte {
			var buf bytes.Buffer
			tw := tar.NewWriter(&buf)
			_ = tw.WriteHeader(&tar.Header{Name: "skills/demo/link", Mode: 0o777, Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
			_ = tw.Close()
			return buf.Bytes()
		}(),
	}
	for name, tarball := range cases {
		dest := filepath.Join(t.TempDir(), "skills")
		if err := extractSkillTree(bytes.NewReader(tarball), dest); err == nil {
			t.Errorf("%s: extractSkillTree must refuse", name)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "escape.txt")); !os.IsNotExist(err) {
			t.Errorf("%s: entry escaped the staging dest", name)
		}
	}
}

func TestSkillFetchEnvCarriesNoCredential(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "must-not-leak")
	env := skillFetchEnv()
	for _, kv := range env {
		if strings.Contains(kv, "must-not-leak") {
			t.Fatalf("npx environment carries a credential under %s", strings.SplitN(kv, "=", 2)[0])
		}
	}
	if !slices.Contains(env, "GIT_TERMINAL_PROMPT=0") || !slices.Contains(env, "DO_NOT_TRACK=1") {
		t.Fatalf("npx environment lost its pins: %v", env)
	}
}

func TestExtractSkillTreePreservesWhitespaceNames(t *testing.T) {
	t.Parallel()
	dest := filepath.Join(t.TempDir(), "skills")
	tarball := skillTreeTar(t, map[string]string{"skills/demo/data ": "x"})
	if err := extractSkillTree(bytes.NewReader(tarball), dest); err != nil {
		t.Fatalf("extractSkillTree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "demo", "data ")); err != nil {
		t.Fatalf("whitespace name not preserved: %v", err)
	}
}

func TestSkillBoxFindBoundsOutputAndCleansLog(t *testing.T) {
	t.Parallel()
	be := &fakeSkillBox{}
	transport := skillBoxTransport{router: usersandbox.NewSandboxRouter(be, config.SandboxConfig{Image: "box:test"})}
	out, err := transport.find(t.Context(), "identity-1", "docx")
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if out != "ok" {
		t.Fatalf("find output = %q, want ok", out)
	}
	if be.resolvedIdentity != "identity-1" {
		t.Fatalf("resolved box identity = %q, want identity-1", be.resolvedIdentity)
	}
	joined := strings.Join(be.commands, "\n")
	if !strings.Contains(joined, "npx skills find 'docx'") {
		t.Fatalf("find command missing from box execs:\n%s", joined)
	}
	if !strings.Contains(joined, "tail -c 262144 '/tmp/.aura-skill-find-") {
		t.Fatalf("find output not bounded by tail -c 262144:\n%s", joined)
	}
	if !strings.Contains(joined, "rm -rf -- '/tmp/.aura-skill-find-") {
		t.Fatalf("find log not cleaned up by deferred removal:\n%s", joined)
	}
}

func TestSkillBoxFindCleanupSurvivesCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	be := &fakeSkillBox{cancelOnFind: cancel}
	transport := skillBoxTransport{router: usersandbox.NewSandboxRouter(be, config.SandboxConfig{Image: "box:test"})}
	if _, err := transport.find(ctx, "identity-1", "docx"); err != nil {
		t.Fatalf("find: %v", err)
	}
	if be.cleanupCtxErr != nil {
		t.Fatalf("cleanup ctx already cancelled: %v", be.cleanupCtxErr)
	}
	if !be.cleanupDeadline {
		t.Fatal("cleanup ctx has no bounded deadline")
	}
	if !strings.Contains(strings.Join(be.commands, "\n"), "rm -rf -- '/tmp/.aura-skill-find-") {
		t.Fatal("find log not cleaned up after cancellation")
	}
}
