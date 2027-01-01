package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	pathpkg "path"
	"strings"
	"time"
	"unicode"

	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// MCPFileSink puts the files an MCP tool result carried into the caller's box, at
// /workspace/mcp-files/<request-id>-<tool-call-id>/<server>/<name>, and asks the call's
// cleanup to remove that directory. A call that settles in its turn hands its cleanup to
// the turn, which keeps the files across an ask_user pause; one moved to the background
// hands it to the turn that reads its result (background_calls.go), which is why the
// directory is the call's and not the turn's: a turn ending must not take the files of a
// call still on its way. It writes through the router seam document_open uses, for the
// reason document_open gives: a path the agent is handed must be one shell_exec and
// fs_read can open.
//
// It lives here, not in mcptools, so the MCP bridge never imports the sandbox; the
// bridge sees it as mcptools.FileSink.
type MCPFileSink struct {
	Router *usersandbox.SandboxRouter
}

const (
	mcpFilesBoxDir = boxWorkspaceRoot + "/mcp-files"
	// maxMCPFileNameBytes keeps a server's file name well under the 255-byte limit of
	// every filesystem the box mounts, with room left for a -N suffix.
	maxMCPFileNameBytes = 200
	// maxMCPExtensionBytes is the longest suffix still kept as an extension when a
	// long name is cut; anything longer is part of the name.
	maxMCPExtensionBytes = 16
	// staleMCPCallDirAge is above the life of a card that sends one of these files on: two
	// days of waiting (AURA_ASKUSER_PAUSE_TTL_SEC) and then the run. A call directory's
	// mtime is set when its server subdirectory is created, and its age counts from there.
	staleMCPCallDirAge = 72 * time.Hour
)

// mcpFileExtensions gives a nameless or extensionless file an extension from its
// MIME type. It lists the types mail and chat actually carry; any other type gets no
// extension rather than a guess.
var mcpFileExtensions = map[string]string{
	"application/pdf": ".pdf",
	"audio/mp4":       ".m4a",
	"audio/mpeg":      ".mp3",
	"audio/ogg":       ".ogg",
	"image/gif":       ".gif",
	"image/jpeg":      ".jpg",
	"image/png":       ".png",
	"image/webp":      ".webp",
	"text/plain":      ".txt",
	"video/mp4":       ".mp4",
}

// Materialize writes every part it can and reports each part's outcome, in order.
// A part it cannot write is reported with the reason, and the others still go in.
func (s *MCPFileSink) Materialize(ctx context.Context, server string, parts []mcp.FilePart) []mcp.FileOutcome {
	out := make([]mcp.FileOutcome, len(parts))
	pending := make([]int, 0, len(parts))
	total := 0
	for i, part := range parts {
		if refusal := part.Refusal(); refusal != "" {
			out[i] = part.NotMaterialized(refusal)
		} else {
			pending = append(pending, i)
		}
		total += part.CallBytes()
	}
	if len(pending) == 0 {
		return out
	}
	w, reason := s.open(ctx, server, total)
	if reason == "" {
		// No lock: the listing and the writes are this call's alone, because the
		// directory is (open), even when executeBatch runs the calls of one assistant
		// message on parallel workers.
		if err := w.listTaken(ctx); err != nil {
			reason = "sandbox unavailable: " + err.Error()
		}
	}
	for _, i := range pending {
		if reason != "" {
			out[i] = parts[i].NotMaterialized(reason)
			continue
		}
		out[i] = w.write(ctx, parts[i])
	}
	return out
}

// open routes to the caller's box and prepares the call's directory. The call's cleanup
// owns it, so it is registered for removal before anything is written into it.
func (s *MCPFileSink) open(ctx context.Context, server string, total int) (*mcpFileWriter, string) {
	cleanup := TurnCleanupFromContext(ctx)
	requestID, toolCallID := RequestIDFromContext(ctx), ToolCallIDFromContext(ctx)
	if cleanup == nil || requestID == "" || toolCallID == "" {
		// Nothing would ever remove the file: toolpipe, the docs MCP and a readiness
		// probe get the text alone.
		return nil, "no agent turn owns the file"
	}
	if total > mcp.MaxCallFileBytes {
		return nil, mcp.CallCapExceeded()
	}
	handle, err := s.Router.Route(ctx)
	if err != nil {
		return nil, "sandbox unavailable: " + err.Error()
	}
	callDir := pathpkg.Join(mcpFilesBoxDir, mcpPathSegment(requestID+"-"+toolCallID))
	cleanup.Add(handle.ContainerID+":"+callDir, func(ctx context.Context) error {
		return removeBoxDir(ctx, s.Router, handle, callDir)
	})
	dir := pathpkg.Join(callDir, mcpPathSegment(server))
	return &mcpFileWriter{router: s.Router, handle: handle, callDir: callDir, dir: dir}, ""
}

// staleCallDirSweep is the shell command that removes the call directories under
// mcpFilesBoxDir older than staleMCPCallDirAge, except keep, the one this call writes
// into. A turn whose process died (an updater restart, an OOM kill) never ran its own
// removal, and a turn that paused for the user leaves it on purpose; nothing else would. It writes nothing to stdout, and the caller chains it
// with `;`, so neither its output nor its exit status reaches what follows.
func staleCallDirSweep(keep string) string {
	return fmt.Sprintf("find %s -mindepth 1 -maxdepth 1 -type d -mmin +%d ! -path %s -exec rm -rf -- {} + 2>/dev/null",
		ShellQuoteArg(mcpFilesBoxDir), int(staleMCPCallDirAge/time.Minute), ShellQuoteArg(keep))
}

func removeBoxDir(ctx context.Context, router *usersandbox.SandboxRouter, h usersandbox.BoxHandle, dir string) error {
	res, err := router.Exec(ctx, h, usersandbox.ExecRequest{Command: "rm -rf -- " + ShellQuoteArg(dir)})
	if err != nil {
		return fmt.Errorf("remove %s: %w", dir, err)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("remove %s: exit %d: %s", dir, res.ExitCode, strings.TrimSpace(string(res.Stderr)))
	}
	return nil
}

// mcpFileWriter writes one call's files into one directory (dir, under the call's
// callDir) of one box.
type mcpFileWriter struct {
	router  *usersandbox.SandboxRouter
	handle  usersandbox.BoxHandle
	callDir string
	dir     string
	taken   map[string]bool
}

// listTaken reads what the directory already holds, so a second file of the same name
// in the same result gets a -2 instead of overwriting the first. A dir that does not
// exist yet is empty. The same exec first sweeps the call directories an unclean exit
// left behind, and its failure cannot fail the listing.
func (w *mcpFileWriter) listTaken(ctx context.Context) error {
	command := staleCallDirSweep(w.callDir) + "; ls -1A -- " + ShellQuoteArg(w.dir) + " 2>/dev/null"
	res, err := w.router.Exec(ctx, w.handle, usersandbox.ExecRequest{Command: command})
	if err != nil {
		return err
	}
	w.taken = map[string]bool{}
	for name := range strings.SplitSeq(string(res.Stdout), "\n") {
		if name != "" {
			w.taken[name] = true
		}
	}
	return nil
}

func (w *mcpFileWriter) write(ctx context.Context, part mcp.FilePart) mcp.FileOutcome {
	name := uniqueMCPFileName(mcpFileName(part.Name, part.MIMEType), w.taken)
	boxPath := pathpkg.Join(w.dir, name)
	if err := writeBoxFile(ctx, w.router, w.handle, boxPath, int64(len(part.Data)), bytes.NewReader(part.Data)); err != nil {
		return part.NotMaterialized("write failed: " + err.Error())
	}
	w.taken[name] = true
	sum := sha256.Sum256(part.Data)
	return mcp.FileOutcome{
		Path:      boxPath,
		Name:      name,
		MIMEType:  part.MIMEType,
		SizeBytes: int64(len(part.Data)),
		SHA256:    hex.EncodeToString(sum[:]),
	}
}

// mcpFileName makes a server's file name one path component the box can hold, the
// rule document_open applies to its file names (documents.ValidateStagedFileName):
// the last segment of whatever path it names, without leading dots or spaces or
// control characters, at most maxMCPFileNameBytes, and with an extension from its
// MIME type when it has none. Inner spaces and accents stay: they are part of the name
// the human knows the file by.
func mcpFileName(name, mimeType string) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	// Dots and spaces go together: the document_open rule trims spaces and then refuses a
	// leading dot, so trimming them one after the other would leave ". .pdf" as " .pdf".
	name = strings.TrimSpace(strings.TrimLeftFunc(name, func(r rune) bool { return r == '.' || unicode.IsSpace(r) }))
	if name == "" {
		name = "file"
	}
	if pathpkg.Ext(name) == "" {
		base, _, _ := strings.Cut(mimeType, ";")
		name += mcpFileExtensions[strings.ToLower(strings.TrimSpace(base))]
	}
	if len(name) > maxMCPFileNameBytes {
		ext := pathpkg.Ext(name)
		if len(ext) > maxMCPExtensionBytes {
			ext = ""
		}
		stem := utf8cut.Prefix(strings.TrimSuffix(name, ext), maxMCPFileNameBytes-len(ext))
		name = strings.TrimSpace(stem) + ext
	}
	return name
}

// uniqueMCPFileName is name, or name with the first free -N before its extension.
func uniqueMCPFileName(name string, taken map[string]bool) string {
	if !taken[name] {
		return name
	}
	ext := pathpkg.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 2; ; n++ {
		if candidate := fmt.Sprintf("%s-%d%s", stem, n, ext); !taken[candidate] {
			return candidate
		}
	}
}

// mcpPathSegment reduces a host-side name -- a mounted server's, a request id -- to
// one directory name: ASCII letters, digits, '-', '_' and '.', no leading dot.
func mcpPathSegment(s string) string {
	seg := strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_.", r)) {
			return r
		}
		return '_'
	}, s)
	if seg = strings.TrimLeft(seg, "."); seg == "" {
		return "_"
	}
	return seg
}
