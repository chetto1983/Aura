// Package shellbox is the workspace container double the shell_exec tests share. It is apart from
// agenttest because agenttest imports agent, whose own tests use it.
package shellbox

import (
	"context"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// Box runs nothing: each command shell_exec wraps is logged as "<dir>: <command>" and answered
// with the cwd marker the shell's tracking reads, a cd moving the directory. A probe finds every
// directory.
type Box struct {
	// ResolveErr, when set, is a box that cannot be routed.
	ResolveErr error

	mu  sync.Mutex
	ran []string
}

// Shell returns a shell_exec that runs in the box.
func (b *Box) Shell() *tools.ShellExec {
	return &tools.ShellExec{Router: usersandbox.NewSandboxRouter(b, config.SandboxConfig{
		Image: "aura-sandbox:test", CPULimit: 1, MemoryLimit: 1 << 30, PidsLimit: 128,
	})}
}

// Commands lists what the box ran, in order.
func (b *Box) Commands() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.ran)
}

// Resolve routes the identity to a container of its own, or fails with ResolveErr.
func (b *Box) Resolve(_ context.Context, spec usersandbox.SandboxSpec) (usersandbox.BoxHandle, error) {
	if b.ResolveErr != nil {
		return usersandbox.BoxHandle{}, b.ResolveErr
	}
	return usersandbox.BoxHandle{ContainerID: "box-" + spec.IdentityID, IdentityID: spec.IdentityID}, nil
}

// Exec logs a wrapped command and answers it; any other request succeeds empty.
func (b *Box) Exec(_ context.Context, _ usersandbox.BoxHandle, req usersandbox.ExecRequest) (usersandbox.ExecResult, error) {
	command, wrapped := strings.CutPrefix(req.Command, "{\n")
	if !wrapped {
		return usersandbox.ExecResult{}, nil
	}
	command, _, _ = strings.Cut(command, "\n}\n")
	dir := req.Dir
	if dir == "" {
		dir = "/workspace"
	}
	b.mu.Lock()
	b.ran = append(b.ran, dir+": "+command)
	b.mu.Unlock()
	if target, ok := strings.CutPrefix(command, "cd "); ok {
		if !strings.HasPrefix(target, "/") {
			target = path.Join(dir, target)
		}
		dir = target
	}
	return usersandbox.ExecResult{Stdout: []byte("done\n__AURA_CWD__ " + dir + "\n")}, nil
}

// Suspend does nothing.
func (b *Box) Suspend(context.Context, usersandbox.BoxHandle) error { return nil }

// Resume does nothing.
func (b *Box) Resume(context.Context, usersandbox.BoxHandle) error { return nil }

// Stop does nothing.
func (b *Box) Stop(context.Context, usersandbox.BoxHandle) error { return nil }
