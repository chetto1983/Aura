// chat_repl.go holds the Runner-driven REPL loop, the inline kind-specific pause
// rendering (D-A3-02), the two-stage Ctrl+C wiring, and the list/search printers
// split out of chat.go (refactor-on-touch, ≤600 LOC). The loop drives
// runner.Runner.Turn and resumes a pause via SubmitAnswer + Turn(convID,nil).
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/obs"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/google/uuid"
)

// newTracer wires the OTel TracerProvider from the AURA_OTEL_* config (flushed by
// the caller on exit). Extracted from the old runChat so the REPL boot path reuses it.
func newTracer(ctx context.Context, cfg *config.Config) (agent.TracerProvider, error) {
	v, _, _ := buildInfo()
	shutdown, err := obs.Init(ctx, obs.Config{
		Service:      "aura",
		Version:      v,
		OtelExporter: cfg.OtelExporter,
		OtelEndpoint: cfg.OtelEndpoint,
	})
	if err != nil {
		return nil, err
	}
	return obs.ShutdownFunc(shutdown), nil
}

// chatLoop is the testable REPL core. It reads a user line, drives runner.Turn,
// streams prose + the cost footer, handles a pause inline, and quits on EOF /
// `/exit` / a second consecutive Ctrl+C. History is durable (the Runner persists
// each turn) — the loop holds none in memory.
func chatLoop(ctx context.Context, d replDeps) error {
	// Session-end cleanup: auto-resolve orphan pendings + JOIN the auto-title
	// WaitGroup so a background title worker cannot outlive the REPL (Req#11,
	// goleak-clean). chatLoop owns this so every caller — production runReplOrExit
	// and the white-box tests that drive chatLoop directly — drains workers on exit.
	defer func() { _ = d.run.Stop(context.Background(), d.convID) }()

	// WR-01: ONE bufio.Reader over d.in for the whole REPL. bufio reads ahead in
	// blocks, so a second reader over the same (piped/scripted) stdin would see EOF
	// or garbage once this one buffers — the pause-answer path threads this same
	// reader rather than constructing its own.
	reader := bufio.NewReader(d.in)
	for {
		_, _ = fmt.Fprint(d.out, "› ")
		line, readErr := reader.ReadString('\n')
		line = trimLine(line)

		if line == exitCommand {
			_, _ = fmt.Fprintln(d.out, "bye")
			return nil
		}
		if line != "" {
			if err := runUserTurn(ctx, d, line, reader); err != nil {
				if errors.Is(err, context.Canceled) {
					_, _ = fmt.Fprintln(d.out, "\n\x1b[2m· interrotto\x1b[0m")
					continue
				}
				_, _ = fmt.Fprintln(d.errOut, "turn error:", err)
				continue
			}
		}

		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				_, _ = fmt.Fprintln(d.out)
				return nil
			}
			return readErr
		}
	}
}

// runUserTurn drives one user message through the Runner, then drains any pause
// loop until the conversation is no longer paused. A first Ctrl+C aborts the turn
// (context.Canceled); a second between turns quits via the default handler.
func runUserTurn(ctx context.Context, d replDeps, userMsg string, reader *bufio.Reader) error {
	msg := userMsg
	paused, err := driveTurn(ctx, d, &msg)
	if err != nil {
		return err
	}
	// Resume loop: while the round paused, render each pending, collect the answer,
	// submit it, and continue with Turn(convID, nil) once nothing is unresolved. A
	// cancel terminates the turn (CR-01): the Runner injected the terminating tool
	// answers and auto-resolved the pendings, so the loop ends — it does NOT drive a
	// fresh Turn(nil) over the cancelled round.
	for paused {
		remaining, cancelled, rerr := renderAndAnswerPauses(ctx, d, reader)
		if rerr != nil {
			return rerr
		}
		if cancelled {
			return nil
		}
		if remaining > 0 {
			continue // more pendings to answer before the loop can continue
		}
		paused, err = driveTurn(ctx, d, nil)
		if err != nil {
			return err
		}
	}
	return nil
}

// driveTurn runs one runner.Turn, streaming prose + the cost footer, and reports
// whether the round ended in a pause (an Actions.AwaitingInput Event was seen).
func driveTurn(ctx context.Context, d replDeps, userMsg *string) (paused bool, err error) {
	turnCtx, cancel, aborted := d.newTurnCtx(ctx)
	defer cancel()

	// Mint the turn's parent operation. Every tool the agent dispatches derives its own
	// idempotency child from this one (deriveToolOperationContext), and with no parent there
	// is no child: under a strict profile the gateway then refuses every mutating call with
	// "operation context missing". The HTTP ingress and the scheduler already mint theirs;
	// this REPL — `aura shell`, the primary interactive terminal — did not, so on a strict
	// deployment it could not run a single mutating tool. Invisible under dev/local_trusted,
	// where Decide short-circuits before ever looking for an operation.
	if opCtx, opErr := replTurnOperation(turnCtx); opErr != nil {
		return false, opErr
	} else {
		turnCtx = opCtx
	}

	answer, finish, usage, sawPause, runErr := renderRunnerTurn(d.out, d.run.Turn(turnCtx, d.convID, userMsg))
	_ = answer
	if runErr != nil {
		if aborted() || errors.Is(runErr, context.Canceled) {
			return false, context.Canceled
		}
		return false, runErr
	}
	if aborted() {
		return false, context.Canceled
	}
	if sawPause {
		return true, nil
	}
	// Only print the cost footer on a completed (non-paused) round.
	_, _ = fmt.Fprintln(d.out)
	_, _ = fmt.Fprintln(d.out, costFooterFromFinish(d.cfg, usage, finish))
	return false, nil
}

// renderAndAnswerPauses prints every pending pause inline (priority DESC, created_at
// ASC — the Store's ListPending order), collects the user's answer per kind, and
// submits it. It returns the remaining unresolved count after submitting and whether
// the answer was a cancel (which terminates the turn, CR-01).
func renderAndAnswerPauses(ctx context.Context, d replDeps, reader *bufio.Reader) (int, bool, error) {
	pending, err := d.run.PendingFor(ctx, d.convID)
	if err != nil {
		return 0, false, err
	}
	if len(pending) == 0 {
		return 0, false, nil
	}
	p := pending[0] // answer one at a time in FIFO order
	resp := promptForPause(d, p, reader)
	directive, err := d.run.SubmitAnswer(ctx, p.Token, resp)
	if err != nil {
		return 0, false, err
	}
	return directive.Remaining, resp.Action == askuser.ActionCancel, nil
}

// promptForPause renders the pause inline per kind (D-A3-02) and reads the answer:
// clarification = free-text; approval = [y/N] default No, or numbered 1..N plus Decline when it
// offers options; choice = numbered 1..N.
// It reads from the SHARED REPL reader (WR-01) — never a fresh bufio.Reader over the
// same stdin, which would drop buffered scripted input.
func promptForPause(d replDeps, p askuser.Pending, reader *bufio.Reader) runner.ResponseInput {
	opts := decodePauseOptions(p.Options)
	switch {
	case p.Kind == tools.KindApproval && len(opts) == 0:
		_, _ = fmt.Fprintf(d.out, "\n\x1b[1m? %s\x1b[0m [y/N] ", pauseText(p))
		line, _ := reader.ReadString('\n')
		if isYes(trimLine(line)) {
			return runner.ResponseInput{Action: askuser.ActionAccept, Content: "yes"}
		}
		return runner.ResponseInput{Action: askuser.ActionDecline}
	// An approval that offers options is answered by one, as a choice is (ruling T12-C4, the
	// unified-approval spec's "Cards on every surface" amendment): its accept must name a stored
	// option. It also lists the decline as the last choice, which anything else answers too.
	case p.Kind == tools.KindApproval || p.Kind == tools.KindChoice:
		_, _ = fmt.Fprintf(d.out, "\n\x1b[1m? %s\x1b[0m\n", pauseText(p))
		for i, o := range opts {
			_, _ = fmt.Fprintf(d.out, "  %d) %s\n", i+1, o.Label)
		}
		choices := len(opts)
		if p.Kind == tools.KindApproval {
			choices++
			_, _ = fmt.Fprintf(d.out, "  %d) %s\n", choices, replDeclineLabel)
		}
		_, _ = fmt.Fprint(d.out, "select 1-", choices, ": ")
		line, _ := reader.ReadString('\n')
		if idx, ok := parseChoice(trimLine(line), len(opts)); ok {
			return runner.ResponseInput{Action: askuser.ActionAccept, Content: opts[idx].Value}
		}
		return runner.ResponseInput{Action: askuser.ActionDecline}
	default: // clarification
		_, _ = fmt.Fprintf(d.out, "\n\x1b[1m? %s\x1b[0m\n› ", p.Question)
		line, _ := reader.ReadString('\n')
		return runner.ResponseInput{Action: askuser.ActionAccept, Content: trimLine(line)}
	}
}

// replDeclineLabel names the decline on a numbered card. The REPL's copy is English: the
// options above it print the stored labels, which are the gateway's English fallback ("Approve
// once"), and the decline is the one choice a card does not store, so the REPL names it.
const replDeclineLabel = "Decline"

// pauseText is the card's question, plus the target its presentation names: the gateway's
// question carries the arguments, not the target.
func pauseText(p askuser.Pending) string {
	if card, ok := approvaltext.FromContext(p.ResumeContext); ok && card.Params["target"] != "" {
		return p.Question + "\ntarget: " + card.Params["target"]
	}
	return p.Question
}

// pauseRenderOption is the decoded {label, value} the choice renderer uses.
type pauseRenderOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// decodePauseOptions parses the paused_states.options jsonb into label/value pairs.
func decodePauseOptions(raw []byte) []pauseRenderOption {
	if len(raw) == 0 {
		return nil
	}
	var opts []pauseRenderOption
	if err := json.Unmarshal(raw, &opts); err != nil {
		return nil
	}
	return opts
}

// isYes reports whether a line is an affirmative answer (default is No).
func isYes(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "y", "yes", "s", "si", "sì":
		return true
	default:
		return false
	}
}

// parseChoice parses a 1..n selection into a 0-based index.
func parseChoice(s string, n int) (int, bool) {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || v < 1 || v > n {
		return 0, false
	}
	return v - 1, true
}

// trimLine strips BOM, trailing newline/CR, and surrounding spaces from a read line.
func trimLine(s string) string {
	s = strings.TrimPrefix(s, "\ufeff")
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	start, end := 0, len(s)
	for start < end && s[start] == ' ' {
		start++
	}
	for end > start && s[end-1] == ' ' {
		end--
	}
	return s[start:end]
}

// signalTurnCtx wires the two-stage Ctrl+C (D-10): the returned ctx is cancelled on
// the first SIGINT of this turn; aborted() reports whether it fired.
func signalTurnCtx(parent context.Context) (context.Context, context.CancelFunc, func() bool) {
	ctx, cancel := signal.NotifyContext(parent, os.Interrupt, syscall.SIGINT)
	abortedFn := func() bool { return ctx.Err() != nil }
	return ctx, cancel, abortedFn
}

// printConversationList renders the `aura chat list` table: id, title, model,
// token totals, and the aggregated total_cost_usd (Req#9 / SC: non-zero cost), partial or
// unknown when it leaves unpriced turns out (Conversation.CostDisplay).
func printConversationList(convs []conversations.Conversation) {
	if len(convs) == 0 {
		fmt.Println("ok: no conversations")
		return
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "ID\tSTATUS\tTITLE\tTOKENS\tCOST_USD")
	for _, c := range convs {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\n",
			c.ID, c.Status, c.DisplayTitle(), c.TotalInputTokens+c.TotalOutputTokens, c.CostDisplay())
	}
	_ = w.Flush()
}

// printSearchResults renders conv_id|seq|similarity|excerpt with an app-side excerpt
// window over the locked FTS query (D-A5-03).
func printSearchResults(query string, hits []conversations.SearchResult) {
	if len(hits) == 0 {
		fmt.Println("ok: no matching turns")
		return
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "CONVERSATION\tSEQ\tSIMILARITY\tEXCERPT")
	for _, h := range hits {
		_, _ = fmt.Fprintf(w, "%s\t%d\t%.3f\t%s\n",
			h.ConversationID, h.Seq, h.Similarity, conversations.Excerpt(agent.PlainRecord(h.Content), query))
	}
	_ = w.Flush()
}

// replTurnOperation mints the per-turn parent operation the tool dispatcher derives its
// idempotency children from.
//
// Scope is CLICommand — the trusted registry entry this ingress belongs to, and one of the
// four deriveToolOperationContext accepts as a parent. The key is a fresh UUIDv7 per turn
// rather than a fingerprint of the input: two identical prompts in one session are two
// separate intents, and keying them the same would make the second turn replay the first
// turn's tool results instead of running them.
//
// The identity comes from the context (the operator resolved at boot) so the operation is
// owned by the human driving the REPL, not by a service principal.
func replTurnOperation(ctx context.Context) (context.Context, error) {
	// No principal, no operation: return the context untouched so a caller without an
	// identity behaves exactly as before this existed.
	//
	// The tempting fallback — stamping CLIServiceIdentity in — is wrong twice over.
	// WithOperation requires the operation's identity to match the one trusted in the
	// context, so naming it only in the key fails; and putting it in the context CHANGES THE
	// TURN'S PRINCIPAL, which the runner then rejects with "context <service-id> does not own
	// conversation <id>". An operation is not worth silently reassigning who is asking.
	identityID := identityctx.IdentityID(ctx)
	if identityID == "" {
		return ctx, nil
	}
	turnID, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("mint turn operation id: %w", err)
	}
	fingerprint, err := idempotency.FingerprintTyped(struct {
		Version string `json:"version"`
		TurnID  string `json:"turn_id"`
	}{Version: "repl-turn-v1", TurnID: turnID.String()})
	if err != nil {
		return nil, fmt.Errorf("fingerprint turn operation: %w", err)
	}
	return idempotency.WithOperation(ctx, idempotency.Operation{
		Key: idempotency.OperationKey{
			IdentityID: identityID,
			Scope:      idempotency.ScopeCLICommand,
			Key:        "repl-turn:" + turnID.String(),
		},
		Fingerprint: fingerprint,
	})
}
