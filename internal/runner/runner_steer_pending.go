package runner

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/redact"
)

// JobResult is an ended background job as its answer needs it. Record is the turn the model reads
// the result from, Line what the wake asks of it, and Said the turn that stands in for the answer
// when the model gives none. Without a Line there is nothing to answer: the record alone is kept.
type JobResult struct {
	Record string
	Line   string
	Said   string
}

// JobInbox holds the results of ended jobs until their answers are stored.
type JobInbox interface {
	// Job is a job's result, false when nothing is owed for it any more.
	Job(ctx context.Context, identityID, convID, fanoutKey string) (JobResult, bool, error)
	// Settle takes a job's result off the inbox. tell has the person's phone told of it.
	Settle(ctx context.Context, identityID, convID, fanoutKey string, tell bool) error
}

// JobSaidKey is the delivery key of the message that stands in for a job's answer. The job's record
// carries the job's own key.
func JobSaidKey(fanoutKey string) string { return fanoutKey + ":said" }

// answeredCardWait is how long a job's answer lets the conversation go on from a card just answered.
// Its run starts within seconds; a result nobody goes on from was left by a crash.
const answeredCardWait = time.Minute

// turnEnd is how a turn ended, for a caller that answers for it when it ended badly: the turn then
// writes no interrupted notice of its own, unless the person stopped it.
type turnEnd struct{ answered, paused bool }

// PreparePendingSteer is the turn that answers an ended job, under the conversation's lock, which
// the caller holds. False means there is no such turn now: the conversation waits for the person,
// or nothing is owed. Nothing is taken off the inbox before the answer is stored, so a crash at any
// point leaves the job to be answered again, and a job already answered is only settled.
func (r *Runner) PreparePendingSteer(ctx context.Context, convID, fanoutKey string) (iter.Seq2[*agent.Event, error], bool, error) {
	if !threadLockHeld(ctx) {
		return nil, false, errors.New("job answer: conversation lock is required")
	}
	ctx, err := r.scopeContextToConversation(ctx, convID)
	if err != nil {
		return nil, false, err
	}
	if r.jobs == nil {
		return nil, false, nil
	}
	if wait, err := r.jobMustWait(ctx, convID); err != nil || wait {
		return nil, false, err
	}
	job, owed, err := r.jobs.Job(ctx, identityctx.IdentityID(ctx), convID, fanoutKey)
	if err != nil || !owed {
		return nil, false, err
	}
	if job.Line == "" {
		if err := r.recordJob(ctx, convID, fanoutKey, job); err != nil {
			return nil, false, err
		}
		r.settleJob(ctx, convID, fanoutKey, false)
		return nil, false, nil
	}
	return func(yield func(*agent.Event, error) bool) {
		// What the person wrote meanwhile has its own answer, before the job's.
		for ev, err := range r.deliverLeftoverSteer(ctx, convID, noTurn) {
			if !yield(ev, err) || err != nil {
				return
			}
		}
		if wait, err := r.jobMustWait(ctx, convID); err != nil || wait {
			if err != nil {
				yield(nil, err)
			}
			return
		}
		for ev, err := range r.deliverLeftoverSteer(ctx, convID, r.answerJob(ctx, convID, fanoutKey, job)) {
			if !yield(ev, err) {
				return
			}
		}
	}, true, nil
}

func noTurn(func(*agent.Event, error) bool) {}

// jobMustWait reports that a job's answer would come between a card of the conversation and what
// follows it: the card is open, or it was answered a moment ago and its run has not started.
func (r *Runner) jobMustWait(ctx context.Context, convID string) (bool, error) {
	if held, err := r.holdBehindParkedTurn(ctx, convID); err != nil || held {
		return held, err
	}
	if r.pause != nil {
		if cards, err := r.ownCards(ctx, convID); err != nil || len(cards) > 0 {
			return len(cards) > 0, err
		}
	}
	if r.paths == nil {
		return false, nil
	}
	head, err := r.Conv.LatestTurnSeq(ctx, convID)
	if err != nil || head <= 0 {
		return false, err
	}
	last, _, _, err := r.paths.PathAfter(ctx, convID, head, head)
	if err != nil {
		return false, fmt.Errorf("job answer: read the last turn: %w", err)
	}
	return last.Role == llm.RoleTool && time.Since(last.CreatedAt) < answeredCardWait, nil
}

// answerJob writes the job's record and runs the turn that answers it. The job is settled only after
// its answer, a card of that answer, or the message that stands in for it is stored. A daemon that
// is stopping settles nothing and writes nothing more: the next one answers.
func (r *Runner) answerJob(ctx context.Context, convID, fanoutKey string, job JobResult) iter.Seq2[*agent.Event, error] {
	return func(yield func(*agent.Event, error) bool) {
		if err := r.recordJob(ctx, convID, fanoutKey, job); err != nil {
			yield(nil, err)
			return
		}
		var end turnEnd
		var failure error
		listening, unanswered := true, false
		for ev, err := range r.turnLocked(ctx, convID, turnInput{modelUserMsg: &job.Line, followOn: true, end: &end}) {
			if err != nil {
				failure = err
				break
			}
			unanswered = unanswered || agent.GaveNoAnswer(ev)
			if !yield(ev, nil) {
				listening = false
				break
			}
		}
		stopped := errors.Is(ctx.Err(), context.Canceled)
		switch {
		case end.answered && !unanswered, end.paused:
			// A card has its own notice.
			r.settleJob(ctx, convID, fanoutKey, end.answered)
		case r.ShuttingDown():
		case stopped:
			r.settleJob(ctx, convID, fanoutKey, false)
		default:
			said, err := r.sayJob(ctx, convID, fanoutKey, job.Said, failure)
			if err != nil {
				failure = errors.Join(failure, err)
				break
			}
			r.settleJob(ctx, convID, fanoutKey, true)
			if unanswered {
				// The stored turn says that no answer came: these words follow it.
				said = said[1:]
			}
			for _, ev := range said {
				if !listening || !yield(ev, nil) {
					return
				}
			}
			return
		}
		if failure != nil && listening {
			yield(nil, failure)
		}
	}
}

// recordJob writes the turn the model reads a job's result from, which the person is not shown.
func (r *Runner) recordJob(ctx context.Context, convID, fanoutKey string, job JobResult) error {
	if err := r.Conv.AppendTurn(ctx, conversations.AppendTurnParams{
		ConversationID: convID, Role: llm.RoleAssistant, Content: job.Record, DeliveryKey: fanoutKey,
	}); err != nil {
		return fmt.Errorf("record the ended job: %w", err)
	}
	return nil
}

// sayJob stores the message that stands in for a job's answer, and returns it as an answer reads
// live, in the place of whatever the failed one had streamed.
func (r *Runner) sayJob(ctx context.Context, convID, fanoutKey, said string, cause error) ([]*agent.Event, error) {
	reason := "the turn ended with no answer"
	if cause != nil {
		reason = cause.Error()
	}
	slog.Warn("runner: a job's answer failed; the person is given the job's own words",
		"conv", redact.Line(convID), "cause", redact.Line(reason))
	id, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("mint request id: %w", err)
	}
	if err := r.Conv.AppendTurn(context.WithoutCancel(ctx), conversations.AppendTurnParams{
		ConversationID: convID, Role: llm.RoleAssistant, Content: said, DeliveryKey: JobSaidKey(fanoutKey),
	}); err != nil {
		return nil, fmt.Errorf("store the ended job's own words: %w", err)
	}
	answer := fastReplyEvent(convID, id, agent.PlainRecord(said))
	discard := &agent.Event{RequestID: id, Author: answer.Author, ThreadID: convID, Timestamp: answer.Timestamp}
	discard.Actions.DiscardStreamed = true
	return []*agent.Event{discard, fastReplyChunkEvent(answer), answer}, nil
}

// settleJob outlives the turn's context. A failure is only logged: the job is still in the inbox, and
// the next wake finds it answered.
func (r *Runner) settleJob(ctx context.Context, convID, fanoutKey string, tell bool) {
	if err := r.jobs.Settle(context.WithoutCancel(ctx), identityctx.IdentityID(ctx), convID, fanoutKey, tell); err != nil {
		slog.Warn("runner: an answered job was not settled", "conv", redact.Line(convID), "err", redact.Line(err.Error()))
	}
}
