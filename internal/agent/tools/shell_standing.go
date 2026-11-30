package tools

import (
	"context"
	"path"
	"strings"
	"unicode"
)

// StandingApprovals answers whether the caller's identity holds an "always" for one subject.
type StandingApprovals interface {
	StandingApproval(ctx context.Context, tool, action string) bool
}

// The subject is at most 120 runes, under the record's 128: command, " in ", directory, " #" and
// 32 hex digits. A button shows it as "shell_exec <subject>" through approvalLine, which cuts that
// line at 120 runes, so the label can lose the end of the digest; the grant keeps the whole
// subject. Changing these lengths changes every subject, and so every recorded grant.
const (
	standingCommandRunes = 54
	standingDirRunes     = 28
	standingDigestHex    = 32
)

// shellStandingAction is the subject an "always" on a destructive command is kept under. The
// digest pins that command text in that directory; the text covers whatever it points to when it
// runs. The words before it are for the person who reads the list and revokes it.
func shellStandingAction(command, cwd string) string {
	return clipLine(redactModelPreview(command), standingCommandRunes) +
		" in " + clipLine(cwd, standingDirRunes) +
		" #" + ShellApprovalDigest(command, cwd)[:standingDigestHex]
}

func clipLine(s string, limit int) string {
	visible := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	line := strings.Join(strings.Fields(visible), " ")
	if runes := []rune(line); len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return line
}

// standingActionFor is the call's standing subject, or "" where no "always" applies: nothing
// reads grants, the call sets an environment, which can move the target of the same text, or the
// directory is not in its clean form. The digest cleans it lexically while the box resolves `..`
// through symlinks, so /workspace/out/x/.. can be another directory than /workspace/out.
func (s *ShellExec) standingActionFor(command, cwd string, env map[string]string) string {
	if s.Standing == nil || len(env) > 0 || cwd != path.Clean(cwd) {
		return ""
	}
	return shellStandingAction(command, cwd)
}

func (s *ShellExec) standing(ctx context.Context, action string) bool {
	return action != "" && s.Standing.StandingApproval(ctx, "shell_exec", action)
}
