package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	pathpkg "path"
	"slices"
	"strconv"
	"strings"

	"github.com/chetto1983/aura/internal/approvaltext"
)

// shell_exec's own review (D6): a command matching AURA_SHELL_DESTRUCTIVE_PATTERNS needs the
// operator on every profile. The host parks it with a card naming the command and the box
// directory it will run in, and on accept runs exactly that, once.

// trackedCwdBinding prefixes the binding of a call whose cwd the review took from the shell's
// tracking: the accept runs only while the shell is still in that directory (D23, N3).
const trackedCwdBinding = "tracked-cwd:"

// The card refuses a NUL in any line, and bounds each line's length (approvaltext.Valid): each
// refusal names which.
var (
	errShellCardInvalid = errors.New("shell_exec: the approval card for this command cannot be shown (the command or its directory is too long)")
	errShellCardNUL     = errors.New("shell_exec: the approval card for this command cannot be shown (the command or its directory holds a NUL character)")
	// The names alone are shown, joined, and only the env names can outgrow their line.
	errShellEnvInvalid = errors.New("shell_exec: the approval card for this command cannot be shown (the environment variable names it sets are too long together: set fewer of them)")
	errShellEnvNUL     = errors.New("shell_exec: the approval card for this command cannot be shown (an environment variable name it sets holds a NUL character: leave that variable out)")
)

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

// shellApprovalScope closes the card: an accept, once or always, pins the command's text and its
// directory, never the files a variable, a substitution, a glob or a script it runs reaches when
// it runs (operator decision 2026-11-29, "senza limite").
const shellApprovalScope = "\nApproving covers this command text in this directory, and whatever that text points to when it runs."

func shellApprovalQuestion(command, cwd, digest string) string {
	return fmt.Sprintf("Approve shell_exec command?\ncwd: %s\ncommand:\n%s\nsha256: %s", cwd, command, digest)
}

func shellCard(command, cwd string) approvaltext.Presentation {
	return approvaltext.Presentation{Key: approvaltext.ShellKey, Params: map[string]string{
		"cwd": cwd, "command": command, "digest": ShellApprovalDigest(command, cwd),
	}}
}

// addCallOptions adds to the card what the call carries besides its command: the environment it
// sets, by name only since a value can be a secret, and a background run or a timeout of its own.
// It returns the same lines for the canonical question.
func addCallOptions(card approvaltext.Presentation, args shellExecArgs) string {
	if len(args.Env) > 0 {
		card.Params["env"] = strings.Join(slices.Sorted(maps.Keys(args.Env)), ", ")
	}
	if args.Background {
		card.Params["background"] = "true"
	}
	if args.TimeoutMs > 0 {
		card.Params["timeout_ms"] = strconv.FormatInt(args.TimeoutMs, 10)
	}
	var lines strings.Builder
	for _, name := range []string{"env", "background", "timeout_ms"} {
		if value := card.Params[name]; value != "" {
			fmt.Fprintf(&lines, "\n%s: %s", name, value)
		}
	}
	return lines.String()
}

// ReviewCall pins a destructive command to the box directory it will run in. The pattern is
// matched before the box is routed (CR-M3), so a harmless command never starts a box at park
// time; Execute routes first, and a box that cannot route refuses the call either way.
//
// A cwd the model did not write comes from the shell's tracking, which a sibling cd changes
// after this review: such a call is bound to the tracked directory, "" when nothing is tracked
// yet (the conversation's first shell call, or the first after a restart), and Execute refuses
// the accept once the shell is elsewhere (ruling T12-C1). The card and the executed call then
// name the box's starting directory. A cwd the model wrote is the one the operator approves,
// and runs there. Either way the command runs where the card said, or not at all.
func (s *ShellExec) ReviewCall(ctx context.Context, raw json.RawMessage) (CallReview, error) {
	return s.review(ctx, raw, true)
}

// GatewayCard is the card for a command the gateway asks about (an ask policy) and the shell's own
// rule does not: the same command, cwd and digest, so the operator never approves a shell command
// unseen (F-1, operator's ruling 2026-11-30). The gateway's options and subject stay, so it offers
// no "always" of its own.
func (s *ShellExec) GatewayCard(ctx context.Context, raw json.RawMessage) (CallReview, error) {
	return s.review(ctx, raw, false)
}

// review builds the shell's card. ownRule applies the shell's destructive patterns and standing
// grants first; without it every well-formed command gets a card.
func (s *ShellExec) review(ctx context.Context, raw json.RawMessage, ownRule bool) (CallReview, error) {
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
	if ownRule {
		if destructive, err := destructiveShellMatch(command); err != nil || !destructive {
			return CallReview{}, err
		}
	}
	if _, err := s.Router.Route(ctx); err != nil {
		return CallReview{}, fmt.Errorf("shell_exec: your workspace container could not be reached, so the command was not run: %w", err)
	}
	explicit := strings.TrimSpace(args.Cwd) != ""
	tracked := s.trackedCwd(ctx)
	cwd := args.Cwd
	if !explicit {
		cwd = orStartDir(tracked)
	}
	action := ""
	if ownRule {
		if action = s.standingActionFor(command, cwd, args.Env); s.standing(ctx, action) {
			return CallReview{}, nil
		}
	}
	card := shellCard(command, cwd)
	if strings.ContainsRune(command+cwd, 0) {
		return CallReview{}, errShellCardNUL
	}
	if !approvaltext.Valid(card) {
		return CallReview{}, errShellCardInvalid
	}
	if slices.ContainsFunc(slices.Collect(maps.Keys(args.Env)), func(name string) bool { return strings.ContainsRune(name, 0) }) {
		return CallReview{}, errShellEnvNUL
	}
	options := addCallOptions(card, args)
	if !approvaltext.Valid(card) {
		return CallReview{}, errShellEnvInvalid
	}
	review := CallReview{
		Needed: true, Presentation: card, RanNote: "in " + cwd, StandingAction: action,
		Question: shellApprovalQuestion(command, cwd, card.Params["digest"]) + options + shellApprovalScope,
	}
	if !explicit {
		review.Binding = trackedCwdBinding + tracked
	}
	// The model's own arguments with what the card shows: a string always encodes.
	fields["command"], _ = json.Marshal(command)
	fields["cwd"], _ = json.Marshal(cwd)
	executeArgs, err := json.Marshal(fields)
	if err != nil {
		return CallReview{}, fmt.Errorf("shell_exec: encode the reviewed call: %w", err)
	}
	review.ExecuteArgs = executeArgs
	return review, nil
}

// requireReviewedCall stops a destructive command that the operator neither accepted as
// reviewed nor holds an "always" for: no accept at all, or one whose directory is no longer
// the shell's. The accept is read first, so an accepted call keeps its directory check.
func (s *ShellExec) requireReviewedCall(ctx context.Context, raw json.RawMessage, command, cwd string, env map[string]string) error {
	if destructive, err := destructiveShellMatch(command); err != nil || !destructive {
		return err
	}
	dir := orStartDir(cwd)
	if err := RequireApproval(ctx, "shell_exec", raw, approvaltext.Brief(shellCard(command, dir))); err != nil {
		action := s.standingActionFor(command, dir, env)
		if !s.standing(ctx, action) {
			return err
		}
		slog.Info("shell_exec: destructive command run on a standing approval", "subject", action)
		return nil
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
			"Call it again if it is still needed.", command, orStartDir(pinned), tracked))
	}
}

// cwdWasPinnedFromTracking reports an accepted call whose cwd the review took from the shell's
// tracking: the model never wrote it, although the executed arguments carry it.
func cwdWasPinnedFromTracking(ctx context.Context) bool {
	call, ok := ApprovedCallFor(ctx)
	pinned, bound := strings.CutPrefix(call.Binding, trackedCwdBinding)
	return ok && bound && pinned != ""
}

// orStartDir names the box's starting directory for "": nothing tracked, and no cwd written, is
// where a box command runs, the container's WorkingDir (usersandbox's workspace mount).
func orStartDir(dir string) string {
	if dir == "" {
		return boxWorkspaceRoot
	}
	return dir
}

// notRunError is a refusal the model reads verbatim, sentences and all. It is not
// OperatorRequiredError: the operator did approve, so the call is answered, not refused.
type notRunError string

func (e notRunError) Error() string { return string(e) }
