package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	pathpkg "path"
	"strings"

	"github.com/chetto1983/aura/internal/approvaltext"
)

// shell_exec's own review (D6): a command matching AURA_SHELL_DESTRUCTIVE_PATTERNS needs the
// operator on every profile. The host parks it with a card naming the command and the box
// directory it will run in, and on accept runs exactly that, once.

// trackedCwdBinding prefixes the binding of a call whose cwd the review took from the shell's
// tracking: the accept runs only while the shell is still in that directory (D23, N3).
const trackedCwdBinding = "tracked-cwd:"

var errShellCardInvalid = errors.New("shell_exec: the approval card for this command cannot be shown (the command or its directory is too long)")

// ShellApprovalDigest normalizes cwd before hashing (AG-018) so cosmetic variants (/tmp vs /tmp/)
// yield one digest. An empty cwd stays empty (Clean would yield ".").
//
// path.Clean, not filepath.Clean: the cwd this hashes is the directory the command runs in, which is
// a POSIX path INSIDE the box. filepath is the host's path package and on a Windows dev host it
// rewrites "/workspace/sub" to "\workspace\sub" — host path semantics applied to a box path, the
// same category of mistake the one-path collapse exists to remove.
func ShellApprovalDigest(command, cwd string) string {
	if strings.TrimSpace(cwd) != "" {
		cwd = pathpkg.Clean(cwd)
	}
	sum := sha256.Sum256([]byte(cwd + "\x00" + command))
	return hex.EncodeToString(sum[:])
}

func shellApprovalQuestion(command, cwd, digest string) string {
	return fmt.Sprintf("Approve shell_exec command?\ncwd: %s\ncommand:\n%s\nsha256: %s", cwd, command, digest)
}

func shellCard(command, cwd string) approvaltext.Presentation {
	return approvaltext.Presentation{Key: approvaltext.ShellKey, Params: map[string]string{
		"cwd": cwd, "command": command, "digest": ShellApprovalDigest(command, cwd),
	}}
}

// ReviewCall pins a destructive command to the box directory it will run in. The pattern is
// matched before the box is routed (CR-M3), so a harmless command never starts a box at park
// time; Execute routes first, and a box that cannot route refuses the call either way.
//
// A cwd the model did not write comes from the shell's tracking, which a sibling cd changes
// after this review: such a call is bound to it, and Execute refuses the accept once the shell
// has moved. A cwd the model wrote is the one the operator approves, and runs there.
func (s *ShellExec) ReviewCall(ctx context.Context, raw json.RawMessage) (CallReview, error) {
	var args shellExecArgs
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &args) != nil || json.Unmarshal(raw, &fields) != nil || fields == nil ||
		strings.TrimSpace(args.Command) == "" {
		return CallReview{}, nil // Execute refuses the malformed call with its own words
	}
	command := strings.ReplaceAll(args.Command, "\r\n", "\n")
	if _, install := skillsInstallSource(command); install {
		return CallReview{}, nil
	}
	if destructive, err := destructiveShellMatch(command); err != nil || !destructive {
		return CallReview{}, err
	}
	if _, err := s.Router.Route(ctx); err != nil {
		return CallReview{}, fmt.Errorf("shell_exec: your workspace container could not be reached, so the command was not run: %w", err)
	}
	cwd := s.boxWorkdir(ctx, args.Cwd)
	card := shellCard(command, cwd)
	if !approvaltext.Valid(card) {
		return CallReview{}, errShellCardInvalid
	}
	review := CallReview{
		Needed: true, Presentation: card,
		Question: shellApprovalQuestion(command, cwd, card.Params["digest"]),
	}
	// The model's own arguments with what the card shows: a string always encodes.
	fields["command"], _ = json.Marshal(command)
	if cwd != "" {
		fields["cwd"], _ = json.Marshal(cwd)
		review.RanNote = "in " + cwd
		if strings.TrimSpace(args.Cwd) == "" {
			review.Binding = trackedCwdBinding + cwd
		}
	}
	executeArgs, err := json.Marshal(fields)
	if err != nil {
		return CallReview{}, fmt.Errorf("shell_exec: encode the reviewed call: %w", err)
	}
	review.ExecuteArgs = executeArgs
	return review, nil
}

// requireReviewedCall stops a destructive command that the operator did not accept as reviewed:
// no accept at all, or one whose directory is no longer the shell's.
func (s *ShellExec) requireReviewedCall(ctx context.Context, raw json.RawMessage, command, cwd string) error {
	if destructive, err := destructiveShellMatch(command); err != nil || !destructive {
		return err
	}
	if err := RequireApproval(ctx, "shell_exec", raw, approvaltext.Brief(shellCard(command, cwd))); err != nil {
		return err
	}
	call, _ := ApprovedCallFor(ctx)
	pinned, bound := strings.CutPrefix(call.Binding, trackedCwdBinding)
	if !bound {
		return nil
	}
	switch tracked := s.trackedCwd(ctx); tracked {
	case pinned:
		return nil
	case "":
		// The tracked map is in memory: a restart empties it, and a cd that ran before it is lost.
		return notRunError(fmt.Sprintf("`%s` was approved for %s, but the shell's working directory was reset since: "+
			"it was not run. Call it again if it is still needed.", command, pinned))
	default:
		return notRunError(fmt.Sprintf("`%s` was approved for %s but the shell is now in %s: it was not run. "+
			"Call it again if it is still needed.", command, pinned, tracked))
	}
}

// notRunError is a refusal the model reads verbatim, sentences and all. It is not
// OperatorRequiredError: the operator did approve, so the call is answered, not refused.
type notRunError string

func (e notRunError) Error() string { return string(e) }
