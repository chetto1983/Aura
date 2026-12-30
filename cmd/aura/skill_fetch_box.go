package main

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
	"github.com/chetto1983/aura/internal/skills"
)

// skill_fetch_box.go is the production skill-install transport (issue #419): the
// `npx skills` CLI — third-party install scripts included — runs inside the
// installing identity's sandbox box, the same containment shell_exec gets, and
// only the staged .claude/skills tree crosses back to the daemon, where the
// existing validation/write/audit path runs unchanged. Before this, the CLI ran
// in the daemon container, whose filesystem, volumes, compose network and (in
// the default profile) docker socket were all reachable from an install script.
//
// A nil router denies, like every other box route: there is no host fallback.

const (
	// skillFetchBoxRoot is where the fetch work dir lives in the box: under
	// /workspace, the one tree CopyArtifactOut can stream back.
	skillFetchBoxRoot = "/workspace/.aura-skill-install-"
	// Caps on the tree copied out of the box. The daemon-side staging dir is a
	// volume, but an install script must not be able to fill it: 256 MiB /
	// 20000 entries is far above any real skill tree and far below a disk.
	skillFetchMaxBytes   = 256 << 20
	skillFetchMaxEntries = 20000
	// skillFetchCleanupTimeout bounds the best-effort box work-dir removal.
	skillFetchCleanupTimeout = 30 * time.Second
	// skillFetchErrorTail bounds how much box output an error carries back.
	skillFetchErrorTail = 2048
	// skillFetchOutputTail / skillFindOutputTail bound, inside the box, how much
	// CLI output crosses back to daemon memory: the full stream lands in a box
	// log file and only its tail is printed. An install script printing forever
	// fills its own box disk, not the daemon.
	skillFetchOutputTail = 65536
	skillFindOutputTail  = 262144
)

// skillBoxTransport adapts the per-identity SandboxRouter onto the skills
// installer's Fetch/Find seams.
type skillBoxTransport struct {
	router *usersandbox.SandboxRouter
}

// fetchFor returns the FetchFunc production wiring hands the Installer. A nil
// router still returns a func: it denies at call time, so an unwired deployment
// refuses installs instead of silently fetching on the host.
func (t skillBoxTransport) fetchFor() skills.FetchFunc { return t.fetch }

// findFor is fetchFor's twin for the catalog CLI fallback.
func (t skillBoxTransport) findFor() skills.FindFunc { return t.find }

// box resolves identity's box, falling back to the caller on ctx and then to
// the seeded local operator — the same resolution Router.Route applies.
func (t skillBoxTransport) box(ctx context.Context, identity string) (usersandbox.BoxHandle, error) {
	if strings.TrimSpace(identity) == "" {
		identity = identityctx.IdentityID(ctx)
	}
	if strings.TrimSpace(identity) == "" {
		identity = identityctx.LocalOperatorIdentity
	}
	return t.router.EnsureBox(ctx, identity)
}

// skillFetchEnv is npx's environment inside the box: the same credential-free
// environment an MCP install resolver gets, never Aura's own. The box backend
// re-scrubs secret-like entries on top of this.
func skillFetchEnv() []string {
	return append(mcp.InstallerEnv(), "GIT_TERMINAL_PROMPT=0", "DO_NOT_TRACK=1")
}

// fetch runs `npx skills add <source> --copy -y` in a fresh work dir inside
// identity's box, then streams the materialized .claude/skills tree back into
// workDir/.claude/skills on the daemon filesystem. The box work dir is removed
// on every path; the staged tree is all that survives.
func (t skillBoxTransport) fetch(ctx context.Context, identity, source, workDir string) error {
	handle, err := t.box(ctx, identity)
	if err != nil {
		return fmt.Errorf("sandbox unavailable: %w", err)
	}
	suffix, err := randomHexSuffix()
	if err != nil {
		return err
	}
	boxWork := skillFetchBoxRoot + suffix
	defer t.removeBoxWork(ctx, handle, boxWork)

	// `--copy` materializes into .claude/skills/<name>/ instead of symlinking
	// into auto-detected agent layouts. No script-disabling flag (D-06/D-07):
	// the box is the blast boundary.
	command := "mkdir -p -- " + tools.ShellQuoteArg(boxWork) +
		" && cd -- " + tools.ShellQuoteArg(boxWork) +
		" && { npx skills add " + tools.ShellQuoteArg(source) + " --copy -y >.aura-fetch.log 2>&1; code=$?; " +
		"tail -c " + strconv.Itoa(skillFetchOutputTail) + " .aura-fetch.log; exit $code; }"
	res, err := t.router.Exec(ctx, handle, usersandbox.ExecRequest{Command: command, Env: skillFetchEnv()}) // nosemgrep -- sandbox box exec, not SQL; source is shell-quoted
	if err != nil {
		return fmt.Errorf("sandbox exec: %w", err)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("exit %d: %s", res.ExitCode, outputTail(res))
	}

	rc, err := t.router.CopyArtifactOut(ctx, handle, boxWork+"/.claude/skills")
	if err != nil {
		return fmt.Errorf("copy staged skill out of the sandbox: %w", err)
	}
	defer func() { _ = rc.Close() }()
	dest := filepath.Join(workDir, ".claude", "skills")
	if err := extractSkillTree(rc, dest); err != nil {
		return fmt.Errorf("stage skill tree from the sandbox: %w", err)
	}
	return nil
}

// find runs `npx skills find <query>` inside identity's box and returns the
// combined output for the catalog parser.
func (t skillBoxTransport) find(ctx context.Context, identity, query string) (string, error) {
	handle, err := t.box(ctx, identity)
	if err != nil {
		return "", fmt.Errorf("sandbox unavailable: %w", err)
	}
	suffix, err := randomHexSuffix()
	if err != nil {
		return "", err
	}
	findLog := "/tmp/.aura-skill-find-" + suffix + ".log"
	// A timeout kills the compound command before its own rm runs; this
	// deferred, detached cleanup is what removes the log then.
	defer t.removeBoxWork(ctx, handle, findLog)
	command := "npx skills find " + tools.ShellQuoteArg(query) +
		" >" + tools.ShellQuoteArg(findLog) + " 2>&1; code=$?; " +
		"tail -c " + strconv.Itoa(skillFindOutputTail) + " " + tools.ShellQuoteArg(findLog) +
		"; rm -f -- " + tools.ShellQuoteArg(findLog) + "; exit $code"
	res, err := t.router.Exec(ctx, handle, usersandbox.ExecRequest{ // nosemgrep -- sandbox box exec, not SQL; query is shell-quoted
		Command: command,
		Env:     skillFetchEnv(),
	})
	if err != nil {
		return "", fmt.Errorf("sandbox exec: %w", err)
	}
	out := string(res.Stdout) + string(res.Stderr)
	if res.ExitCode != 0 {
		return "", fmt.Errorf("exit %d: %s", res.ExitCode, outputTail(res))
	}
	return out, nil
}

// removeBoxWork deletes the fetch work dir from the box, best-effort and
// detached from the caller's cancellation so a cancelled install still cleans
// up after itself.
func (t skillBoxTransport) removeBoxWork(ctx context.Context, handle usersandbox.BoxHandle, boxWork string) {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), skillFetchCleanupTimeout)
	defer cancel()
	_, _ = t.router.Exec(cctx, handle, usersandbox.ExecRequest{ // nosemgrep -- sandbox box exec, not SQL; path is generated here and shell-quoted
		Command: "rm -rf -- " + tools.ShellQuoteArg(boxWork),
	})
}

// randomHexSuffix names one fetch's box work dir; collisions across concurrent
// installs of the same identity must not share a staging tree.
func randomHexSuffix() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("skill fetch work dir suffix: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// outputTail renders the last skillFetchErrorTail bytes of a box exec's
// combined output for an error message.
func outputTail(res usersandbox.ExecResult) string {
	out := strings.TrimSpace(string(res.Stdout) + "\n" + string(res.Stderr))
	if len(out) > skillFetchErrorTail {
		out = "…" + out[len(out)-skillFetchErrorTail:]
	}
	return out
}

// extractSkillTree extracts the CopyArtifactOut tar of the box's
// .claude/skills directory into dest. The tar is untrusted — an install script
// wrote every byte of it — so entries are fenced to dest, symlinks/hardlinks
// and non-regular entries are refused, and the total size and entry count are
// capped. Docker's copy-out roots entries at the copied directory's basename
// ("skills/..."); that one leading component is stripped when present.
func extractSkillTree(r io.Reader, dest string) error {
	if err := os.MkdirAll(dest, 0o750); err != nil {
		return err
	}
	tr := tar.NewReader(r)
	var total int64
	entries := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		entries++
		if entries > skillFetchMaxEntries {
			return fmt.Errorf("staged tree exceeds %d entries", skillFetchMaxEntries)
		}
		rel, err := stagedRelPath(hdr.Name)
		if err != nil {
			return err
		}
		if rel == "" {
			if hdr.Typeflag != tar.TypeDir {
				return fmt.Errorf("refusing staged root entry %q of type %d", hdr.Name, hdr.Typeflag)
			}
			continue // the skills root itself
		}
		target := filepath.Join(dest, filepath.FromSlash(rel))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o750); err != nil {
				return err
			}
		case tar.TypeReg:
			if hdr.Size < 0 || total+hdr.Size > skillFetchMaxBytes {
				return fmt.Errorf("staged tree exceeds %d bytes", skillFetchMaxBytes)
			}
			total += hdr.Size
			if err := writeStagedFile(tr, target, hdr); err != nil {
				return err
			}
		default:
			return fmt.Errorf("refusing staged entry %q of type %d", hdr.Name, hdr.Typeflag)
		}
	}
}

// stagedRelPath fences one tar entry name to a relative path under the staged
// skills root, stripping the copy-out basename prefix. "" means the root.
func stagedRelPath(name string) (string, error) {
	// A ".." component is refused outright, not cleaned into the fence: a tree
	// that tries to leave the skills root is not a skill tree.
	if slices.Contains(strings.Split(name, "/"), "..") {
		return "", fmt.Errorf("refusing staged entry %q outside the skills root", name)
	}
	// Whitespace is part of a file name: never trim it, or a staged resource
	// is silently renamed and references to it break.
	clean := path.Clean("/" + name)
	rel := strings.TrimPrefix(clean, "/")
	if rel == "skills" {
		return "", nil
	}
	rel = strings.TrimPrefix(rel, "skills/")
	if rel == "." || rel == "" {
		return "", nil
	}
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return "", fmt.Errorf("refusing staged entry %q outside the skills root", name)
	}
	return rel, nil
}

// writeStagedFile writes one regular staged file, preserving only the
// executable bit: ownership, setuid and group/world bits from the box never
// cross to the daemon filesystem.
func writeStagedFile(tr *tar.Reader, target string, hdr *tar.Header) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if hdr.Mode&0o111 != 0 {
		mode = 0o700
	}
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode) // #nosec G304 -- target is fenced under the staging dest by stagedRelPath // nosemgrep -- same fence
	if err != nil {
		return err
	}
	_, cerr := io.Copy(f, io.LimitReader(tr, hdr.Size)) // nosemgrep -- hdr.Size is capped by the staged-tree total cap before this copy
	closeErr := f.Close()
	if cerr != nil {
		return cerr
	}
	return closeErr
}
