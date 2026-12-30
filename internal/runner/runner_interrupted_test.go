package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
	"github.com/jackc/pgx/v5/pgconn"
)

// ctxRecordingConv proves the write outlives the context that killed the round. The shared
// fake ignores ctx entirely, which is exactly the property under test here.
type ctxRecordingConv struct {
	*fakeConvStore
	sawCtxErr error
	appended  int
}

func (c *ctxRecordingConv) AppendTurn(ctx context.Context, p conversations.AppendTurnParams) error {
	c.sawCtxErr = ctx.Err()
	c.appended++
	return c.fakeConvStore.AppendTurn(ctx, p)
}

func interruptedFixture(t *testing.T) (*Runner, *ctxRecordingConv, *turnTracker) {
	t.Helper()
	conv := &ctxRecordingConv{fakeConvStore: newFakeConvStore()}
	return &Runner{Conv: conv}, conv, &turnTracker{convID: "conv-1"}
}

// The measured failure: the process goes away mid-round, so the assistant turn that would
// have been written never is, and the conversation keeps a question with nothing after it.
func TestRecordInterruptedRoundWritesTheTurnACancelledRoundNeverWrote(t *testing.T) {
	runner, conv, tracker := interruptedFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := runner.recordInterruptedRound(ctx, tracker, nil); err != nil {
		t.Fatal(err)
	}
	if conv.appended != 1 {
		t.Fatalf("appended %d turns, want the interruption recorded once", conv.appended)
	}
	turns := conv.turns["conv-1"]
	if len(turns) != 1 || !strings.Contains(turns[0].Content, "interrupted") {
		t.Fatalf("turn = %#v, want a marker naming the interruption", turns)
	}
	if turns[0].Interrupted != conversations.InterruptedStopped {
		t.Fatalf("Interrupted = %q, want %q: the cockpit reads the code, never the text", turns[0].Interrupted, conversations.InterruptedStopped)
	}
	// Written BECAUSE the context died, so inheriting its cancellation would drop the only
	// record of the failure — the same reason flushPause uses WithoutCancel.
	if conv.sawCtxErr != nil {
		t.Fatalf("the write inherited the dead context (%v); it must outlive it", conv.sawCtxErr)
	}
}

func TestRecordInterruptedRoundRecordsAFailureThatIsNotACancellation(t *testing.T) {
	runner, conv, tracker := interruptedFixture(t)

	if err := runner.recordInterruptedRound(
		context.Background(), tracker, errors.New("upstream refused")); err != nil {
		t.Fatal(err)
	}
	if conv.appended != 1 {
		t.Fatalf("appended %d turns, want the failure recorded", conv.appended)
	}
}

// A round that answered, and a round that paused to ask the person something, both ended
// the way they were supposed to. Neither may grow a failure turn.
func TestRecordInterruptedRoundStaysOutOfTheWayOfAFinishedRound(t *testing.T) {
	for name, mutate := range map[string]func(*turnTracker){
		"answered": func(tr *turnTracker) { tr.answered = true },
		"paused":   func(tr *turnTracker) { tr.paused = true },
	} {
		t.Run(name, func(t *testing.T) {
			runner, conv, tracker := interruptedFixture(t)
			mutate(tracker)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			if err := runner.recordInterruptedRound(ctx, tracker, nil); err != nil {
				t.Fatal(err)
			}
			if conv.appended != 0 {
				t.Fatalf("a %s round grew a failure turn", name)
			}
		})
	}
}

// No answer, no pause, no cause. That is not a shape this runner produces, and inventing a
// failure for it would put an error into a conversation that never had one.
func TestRecordInterruptedRoundInventsNothingWithoutACause(t *testing.T) {
	runner, conv, tracker := interruptedFixture(t)

	if err := runner.recordInterruptedRound(context.Background(), tracker, nil); err != nil {
		t.Fatal(err)
	}
	if conv.appended != 0 {
		t.Fatalf("a failure turn was invented with no failure to report")
	}
}

func TestRecordInterruptedRoundIsInertWithoutATracker(t *testing.T) {
	runner, conv, _ := interruptedFixture(t)

	if err := runner.recordInterruptedRound(context.Background(), nil, errors.New("boom")); err != nil {
		t.Fatal(err)
	}
	if conv.appended != 0 {
		t.Fatalf("appended %d turns without a round to attribute them to", conv.appended)
	}
}

// The operator saw the marker on the VM and could not tell why. The reason comes from a
// fixed vocabulary keyed on the error class; the upstream text must never reach the turn. The
// English content is what the model reads and stays byte for byte; the code beside it is what
// the cockpit translates (migration 0164).
func TestRecordInterruptedRoundNamesTheReasonWithoutTheUpstreamText(t *testing.T) {
	overloaded := errors.New(`received error while streaming: {"type":"service_unavailable_error",` +
		`"code":"server_is_overloaded","message":"Our servers are currently overloaded."}`)
	// A 429 without Retry-After and a refused key carry none of the words the text reading
	// looks for, so only their status code can classify them.
	rateLimited := fmt.Errorf("stream open: %w", &openai_compat.HTTPError{
		StatusCode: 429, Body: `{"error":{"message":"Rate limit reached for requests"}}`})
	badKey := fmt.Errorf("stream open: %w", &openai_compat.HTTPError{
		StatusCode: 401, Body: `{"error":{"message":"Incorrect API key provided"}}`})
	noCredit := fmt.Errorf("stream open: %w", &openai_compat.HTTPError{
		StatusCode: 402, Body: `{"error":{"message":"Insufficient credits"}}`})
	// The lab VM, 2026-12-18: a tool turn Postgres refused read "invalid", and the cockpit
	// blamed the model provider for an error of Aura's own.
	refusedTurn := fmt.Errorf("persist tool result turn search_files/toolu_1: %w", &pgconn.PgError{
		Code: "22021", Message: `invalid byte sequence for encoding "UTF8": 0xf3 0x0b 0x0b 0x0b`})
	for name, test := range map[string]struct {
		cause  error
		reason string
		code   conversations.InterruptedReason
	}{
		"overloaded provider": {cause: overloaded, reason: "the model provider was unavailable or overloaded", code: conversations.InterruptedUnavailable},
		"rate limited":        {cause: rateLimited, reason: "the model provider was unavailable or overloaded", code: conversations.InterruptedUnavailable},
		"key refused":         {cause: badKey, reason: "the model provider refused the request", code: conversations.InterruptedPermission},
		"canceled":            {cause: context.Canceled, reason: "the run was stopped", code: conversations.InterruptedStopped},
		"deadline":            {cause: context.DeadlineExceeded, reason: "the model did not answer in time", code: conversations.InterruptedTimeout},
		"unclassified":        {cause: errors.New("boom"), reason: "an internal error stopped it", code: conversations.InterruptedInternal},
		"refused":             {cause: errors.New("401 unauthorized"), reason: "the model provider refused the request", code: conversations.InterruptedPermission},
		"no credit":           {cause: noCredit, reason: "the model provider's account has run out of credit", code: conversations.InterruptedCredit},
		"rejected":            {cause: errors.New("invalid request body"), reason: "the model provider rejected the request", code: conversations.InterruptedInvalid},
		"database refused":    {cause: refusedTurn, reason: "an internal error stopped it", code: conversations.InterruptedInternal},
	} {
		t.Run(name, func(t *testing.T) {
			runner, conv, tracker := interruptedFixture(t)
			if err := runner.recordInterruptedRound(context.Background(), tracker, test.cause); err != nil {
				t.Fatal(err)
			}
			want := "[run interrupted before it produced an answer: " + test.reason +
				"; the question above is unanswered — send it again to retry]"
			turns := conv.turns["conv-1"]
			if len(turns) != 1 || turns[0].Content != want {
				t.Fatalf("turn = %#v, want %q", turns, want)
			}
			if turns[0].Interrupted != test.code {
				t.Fatalf("Interrupted = %q, want %q", turns[0].Interrupted, test.code)
			}
			for _, leaked := range []string{"server_is_overloaded", "Our servers", "service_unavailable_error",
				"Rate limit reached", "Incorrect API key"} {
				if strings.Contains(turns[0].Content, leaked) {
					t.Fatalf("the turn leaks upstream text %q: %s", leaked, turns[0].Content)
				}
			}
		})
	}
}
