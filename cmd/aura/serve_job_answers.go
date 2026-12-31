// serve_job_answers.go brings an ended background job to the person: the inbox its answer is made from
// and the chat, on the cockpit or on Telegram, the answer is given in.
package main

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/channels"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/swarm"
)

// jobInbox is the runner's view of the results that wait for their job's answer.
type jobInbox struct {
	pool  *pgxpool.Pool
	queue *steer.PostgresStore
	conv  *conversations.Store
	words locale.Locale
}

var _ runner.JobInbox = jobInbox{}

// jobInboxOrNil is nil without a queue: a nil store in the interface would not read as nil.
func jobInboxOrNil(pool *pgxpool.Pool, queue *steer.PostgresStore, conv *conversations.Store, words locale.Locale) runner.JobInbox {
	if pool == nil || queue == nil || conv == nil {
		return nil
	}
	return jobInbox{pool: pool, queue: queue, conv: conv, words: words}
}

// Job is what the job's answer is made from. A job whose answer was stored by a daemon that stopped
// before it could settle it is settled here, and owes nothing.
func (j jobInbox) Job(ctx context.Context, identityID, convID, fanoutKey string) (runner.JobResult, bool, error) {
	bodies, err := j.queue.JobResults(ctx, identityID, convID, fanoutKey)
	if err != nil || len(bodies) == 0 {
		return runner.JobResult{}, false, err
	}
	answer, err := swarm.AnswerJob(bodies, locale.Report(ctx, j.words))
	if err != nil {
		return runner.JobResult{}, false, err
	}
	// Nobody is told of a stopped job: what the chat says after its record is no answer to it.
	if answer.Line == "" {
		return runner.JobResult(answer), true, nil
	}
	answered, err := j.conv.RecordIsAnswered(ctx, convID, fanoutKey)
	if err != nil {
		return runner.JobResult{}, false, err
	}
	if answered {
		return runner.JobResult{}, false, j.Settle(ctx, identityID, convID, fanoutKey, true)
	}
	return runner.JobResult(answer), true, nil
}

// Settle takes the job's results off the queue and, in the same transaction, has the phone told: only
// the call that took them queues the notice.
func (j jobInbox) Settle(ctx context.Context, identityID, convID, fanoutKey string, tell bool) error {
	identity, err := db.ParseUUID("job identity", identityID)
	if err != nil {
		return err
	}
	return db.WithIdentityTx(ctx, j.pool, identityID, func(q *sqlc.Queries) error {
		return settleJob(ctx, q, identity, convID, fanoutKey, tell)
	})
}

func settleJob(ctx context.Context, q *sqlc.Queries, identity pgtype.UUID, convID, fanoutKey string, tell bool) error {
	taken, err := steer.SettleJobTx(ctx, q, identity, convID, fanoutKey)
	if err != nil || !taken || !tell {
		return err
	}
	return q.QueueJobNotice(ctx, sqlc.QueueJobNoticeParams{IdentityID: identity, FanoutKey: fanoutKey})
}

// jobAnswers starts the answer to an ended job where its chat is.
type jobAnswers struct {
	inbox runner.JobInbox
	chats conversationRecorder
	// channel is the chats outside the cockpit, nil without one.
	channel interface {
		AnswerJob(ctx context.Context, identityID, conversationID, fanoutKey string) (mine, started bool, err error)
	}
	cockpit func(ctx context.Context, identityID, conversationID, fanoutKey string) (bool, error)
}

// start gives the answer in the chat the job was asked for in. A Telegram thread that /clear deleted
// comes back, as it does for the person's next message. A chat deleted from the cockpit does not: its
// job is let go, and the person, who deleted it, is told nothing.
func (a jobAnswers) start(ctx context.Context, identityID, conversationID, fanoutKey string) (bool, error) {
	thread, err := a.chats.KeepChannelThread(ctx, conversationID, identityID)
	if err != nil {
		return false, err
	}
	if thread && a.channel != nil {
		if mine, started, err := a.channel.AnswerJob(ctx, identityID, conversationID, fanoutKey); err != nil || mine {
			return started, err
		}
	}
	exists, err := a.chats.ConversationExists(ctx, conversationID, identityID)
	if err != nil {
		return false, err
	}
	if !exists {
		slog.Info("aura serve: a background job ended in a deleted chat, its result is dropped",
			"conv", redact.Line(conversationID))
		return false, a.inbox.Settle(ctx, identityID, conversationID, fanoutKey, false)
	}
	return a.cockpit(ctx, identityID, conversationID, fanoutKey)
}

// askInChannel shows a worker's question on the channel its chat is on. The cockpit lists it by itself.
func askInChannel(reg *channels.Registry) func(ctx context.Context, identityID, conversationID, pauseToken string) {
	return func(ctx context.Context, identityID, conversationID, pauseToken string) {
		if _, err := reg.ShowPause(ctx, identityID, conversationID, pauseToken); err != nil {
			slog.Warn("aura serve: a background worker's question was not shown on its channel",
				"conv", redact.Line(conversationID), "err", redact.Line(err.Error()))
		}
	}
}
