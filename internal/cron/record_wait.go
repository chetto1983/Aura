package cron

import (
	"context"
	"sync"
	"time"
)

// ConversationTurns is the lock a conversation's answer holds from its start until it is stored. A turn
// that stopped on a card holds it no more. *runner.Runner satisfies it.
type ConversationTurns interface {
	TryLockThread(ctx context.Context, conversationID string) (unlock func(), free bool)
	// LockThread waits for the lock until ctx ends.
	LockThread(ctx context.Context, conversationID string) (unlock func(), err error)
}

// recordWait is the longest a result waits for an answer: the longest a run of the cockpit may last
// (AURA_AGUI_RUN_MAX_WALLCLOCK_SEC's default). Then it is written beside the answer.
const recordWait = time.Hour

// waitingRecord is a result to write in its task's conversation. runID is empty for what no run said.
type waitingRecord struct {
	ctx   context.Context
	task  Task
	runID string
	until time.Time
	write func(ctx context.Context, task Task) error
}

// waitingRecords holds the results that wait, by conversation and in the order they came. A
// conversation is in chats while a goroutine serves it.
type waitingRecords struct {
	mu      sync.Mutex
	chats   map[string][]waitingRecord
	serving sync.WaitGroup
	closing context.Context
	close   context.CancelFunc
}

func newWaitingRecords() *waitingRecords {
	closing, stop := context.WithCancel(context.Background())
	return &waitingRecords{chats: map[string][]waitingRecord{}, closing: closing, close: stop}
}

// whenAnswered writes a result in its task's conversation. During an answer it would stand between the
// question and the answer, for the person and for the model, so it waits for the answer to be stored,
// and the caller does not wait with it. The error is of a result written at once; write logs its own.
func (d *Dispatch) whenAnswered(ctx context.Context, task Task, runID string, write func(context.Context, Task) error) error {
	if d.deps.Turns == nil {
		return write(ctx, task)
	}
	return d.placeRecord(waitingRecord{
		ctx: context.WithoutCancel(ctx), task: task, runID: runID, until: time.Now().Add(recordWait), write: write,
	})
}

func (d *Dispatch) placeRecord(r waitingRecord) error {
	unlock, now := d.writesNow(r)
	if !now {
		return nil
	}
	defer unlock()
	return d.writeRecord(r)
}

// writesNow reports that r is the caller's to write, with the conversation held until unlock. Otherwise
// r is queued behind what waits there already. With Aura closing nothing waits, and nothing is held.
func (d *Dispatch) writesNow(r waitingRecord) (unlock func(), now bool) {
	w, chat := d.waiting, r.task.OriginConversationID
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closing.Err() != nil {
		return func() {}, true
	}
	if _, served := w.chats[chat]; !served {
		if unlock, free := d.deps.Turns.TryLockThread(r.ctx, chat); free {
			return unlock, true
		}
		w.serving.Go(func() { d.serveChat(chat) })
	}
	w.chats[chat] = append(w.chats[chat], r)
	return nil, false
}

// serveChat writes what waits in a conversation once its answer ends, all of it before another starts.
func (d *Dispatch) serveChat(chat string) {
	var unlock func()
	for r, more := d.waiting.next(chat); more; r, more = d.waiting.next(chat) {
		if unlock == nil {
			unlock = d.lockUntilDue(r)
		}
		_ = d.writeRecord(r)
	}
	if unlock != nil {
		unlock()
	}
}

// next takes the conversation's first result, or ends its service when none is left.
func (w *waitingRecords) next(chat string) (r waitingRecord, more bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.chats[chat]) == 0 {
		delete(w.chats, chat)
		return waitingRecord{}, false
	}
	r, w.chats[chat] = w.chats[chat][0], w.chats[chat][1:]
	return r, true
}

// lockUntilDue holds r's conversation once its answer ends. It is nil when r waited long enough, or
// Aura closes.
func (d *Dispatch) lockUntilDue(r waitingRecord) (unlock func()) {
	ctx, cancel := context.WithDeadline(r.ctx, r.until)
	defer cancel()
	defer context.AfterFunc(d.waiting.closing, cancel)()
	unlock, err := d.deps.Turns.LockThread(ctx, r.task.OriginConversationID)
	if err != nil {
		return nil
	}
	return unlock
}

// writeRecord writes r in the conversation its task answers in now: the person may have deleted or
// archived the one it waited in. The main chat can be answering too, and r then waits there.
func (d *Dispatch) writeRecord(r waitingRecord) error {
	ctx, cancel := context.WithTimeout(r.ctx, completeRunTimeout)
	defer cancel()
	home := d.moveTold(ctx, r.task, r.runID)
	if home.OriginConversationID != r.task.OriginConversationID {
		r.task = home
		return d.placeRecord(r)
	}
	return r.write(ctx, home)
}

// WriteWaiting is for Aura closing: what waits is written at once, beside the answers that run, and
// what ends from then on does not wait. It returns once all is written, or with ctx.
func (d *Dispatch) WriteWaiting(ctx context.Context) error {
	if d == nil {
		return nil
	}
	d.waiting.mu.Lock()
	d.waiting.close()
	d.waiting.mu.Unlock()
	written := make(chan struct{})
	go func() {
		d.waiting.serving.Wait()
		close(written)
	}()
	select {
	case <-written:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
