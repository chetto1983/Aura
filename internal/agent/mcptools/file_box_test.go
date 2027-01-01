package mcptools

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// fileBox is a workspace container whose commands run for real, in this host's POSIX shell, with
// /workspace standing for root. It lets a test meet the shell, the links and the file kinds a fake
// that answers from a script would only assume.
type fileBox struct {
	root string
	// resolveErr and execErr, when set, are a box that cannot be had and one that stopped answering.
	resolveErr, execErr error
	// failing makes every command end badly after its output, as a read the disk cut short does.
	failing bool
	// execs counts the commands; before, when set, runs ahead of each, told which it is.
	execs  int
	before func(n int)
}

func newFileBox(t *testing.T) *fileBox {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &fileBox{root: root}
}

func (b *fileBox) sink() *tools.MCPFileSink {
	return &tools.MCPFileSink{Router: usersandbox.NewSandboxRouter(b, config.SandboxConfig{
		Image: "aura-sandbox:test", CPULimit: 1, MemoryLimit: 1 << 30, PidsLimit: 128,
	})}
}

// write puts a file in the box and returns the path the agent knows it by.
func (b *fileBox) write(t *testing.T, name string, data []byte) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(b.root, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return "/workspace/" + name
}

func (b *fileBox) Resolve(_ context.Context, spec usersandbox.SandboxSpec) (usersandbox.BoxHandle, error) {
	return usersandbox.BoxHandle{ContainerID: "box", IdentityID: spec.IdentityID}, b.resolveErr
}

func (b *fileBox) Exec(ctx context.Context, _ usersandbox.BoxHandle, req usersandbox.ExecRequest) (usersandbox.ExecResult, error) {
	b.execs++
	if b.before != nil {
		b.before(b.execs)
	}
	if b.execErr != nil {
		return usersandbox.ExecResult{}, b.execErr
	}
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", strings.ReplaceAll(req.Command, "/workspace", b.root))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		exit, ok := errors.AsType[*exec.ExitError](err)
		if !ok {
			return usersandbox.ExecResult{}, err
		}
		code = exit.ExitCode()
	}
	if b.failing {
		code = 1
	}
	return usersandbox.ExecResult{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: code}, nil
}

// CopyFileInStream is how a tool's result writes its files in the box.
func (b *fileBox) CopyFileInStream(_ context.Context, _ usersandbox.BoxHandle, boxPath string, _ int64, src io.Reader, _ int64) error {
	path := strings.Replace(boxPath, "/workspace", b.root, 1)
	data, err := io.ReadAll(src)
	return errors.Join(err, os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, data, 0o600))
}

func (b *fileBox) Suspend(context.Context, usersandbox.BoxHandle) error { return nil }
func (b *fileBox) Resume(context.Context, usersandbox.BoxHandle) error  { return nil }
func (b *fileBox) Stop(context.Context, usersandbox.BoxHandle) error    { return nil }
