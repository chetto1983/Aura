package tools

import (
	"context"
	"errors"
	"fmt"
	pathpkg "path"
	"strings"

	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// maxBoxPathBytes is Linux's PATH_MAX: nothing longer is a path.
const maxBoxPathBytes = 4096

// The exit codes of readFileCommand's own refusals, above the shell's and head's.
const (
	exitNoFile = iota + 41
	exitNotRegular
	exitOutside
)

// Why ReadFile refuses a path, each with what to do. None repeats the path: a model that wrote the
// content in its place would read it back, and the log would keep it.
var (
	errNotAWorkspacePath error = WrongFileError("it must be the path of a file in /workspace, never the content: save the file there and give its path")
	errNoSuchFile        error = WrongFileError("there is no file at this path: check it, or save the file there first")
	errNotARegularFile   error = WrongFileError("this is not a regular file: give the path of one file, and pack a folder into an archive first")
	errOutsideWorkspace  error = WrongFileError("this path leads outside /workspace: copy the file into /workspace and give the path of the copy")
	errUnreadableFile          = errors.New("the file could not be read: copy it in /workspace and give the path of the copy")
)

// ReadFile reads the file at path, in /workspace of the caller's box, for a tool that takes its
// content. Nothing of it is returned with an error.
func (s *MCPFileSink) ReadFile(ctx context.Context, path string) (mcp.FilePart, error) {
	boxPath := pathpkg.Clean(path)
	if len(path) > maxBoxPathBytes || strings.ContainsRune(path, 0) || !strings.HasPrefix(boxPath, boxWorkspaceRoot+"/") {
		return mcp.FilePart{}, errNotAWorkspacePath
	}
	handle, err := s.Router.Route(ctx)
	if err != nil {
		return mcp.FilePart{}, unreachableBox(err)
	}
	res, err := s.Router.Exec(ctx, handle, usersandbox.ExecRequest{Command: readFileCommand(boxPath)})
	if err != nil {
		return mcp.FilePart{}, unreachableBox(err)
	}
	switch res.ExitCode {
	case 0:
	case exitNoFile:
		return mcp.FilePart{}, errNoSuchFile
	case exitNotRegular:
		return mcp.FilePart{}, errNotARegularFile
	case exitOutside:
		return mcp.FilePart{}, errOutsideWorkspace
	default:
		return mcp.FilePart{}, errUnreadableFile
	}
	if len(res.Stdout) > mcp.MaxFileBytes {
		return mcp.FilePart{}, WrongFileError(fmt.Sprintf("the file is over %d MB, the most one file may be: send a smaller one", mcp.MaxFileBytes>>20))
	}
	return mcp.FilePart{Name: pathpkg.Base(boxPath), Data: res.Stdout}, nil
}

func unreachableBox(err error) error {
	return fmt.Errorf("the workspace could not be reached, so the file was not read: try again shortly (%w)", err)
}

// readFileCommand opens the file once, then judges and reads what it opened: a job still running in
// the box that swaps the path for a link between two looks at it changes neither. The first look keeps
// the shell from opening a pipe, which would wait for a writer.
func readFileCommand(boxPath string) string {
	const opened = "/proc/self/fd/3"
	return fmt.Sprintf(`p=%s; [ -e "$p" ] || exit %d; [ -f "$p" ] || exit %d; exec 3<"$p"; `+
		`case "$(readlink %s)" in %s/*) ;; *) exit %d;; esac; [ -f %s ] || exit %d; `,
		ShellQuoteArg(boxPath), exitNoFile, exitNotRegular,
		opened, boxWorkspaceRoot, exitOutside, opened, exitNotRegular) +
		headCommand(opened, mcp.MaxFileBytes)
}
