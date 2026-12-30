package cron

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// answering is the turn lock of a person's chats: one that is held is being answered.
type answering struct {
	mu    sync.Mutex
	chats map[string]chan struct{}
}

func (a *answering) chat(id string) chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.chats == nil {
		a.chats = map[string]chan struct{}{}
	}
	if a.chats[id] == nil {
		a.chats[id] = make(chan struct{}, 1)
	}
	return a.chats[id]
}

func (a *answering) TryLockThread(_ context.Context, id string) (func(), bool) {
	lock := a.chat(id)
	select {
	case lock <- struct{}{}:
		return func() { <-lock }, true
	default:
		return nil, false
	}
}

func (a *answering) LockThread(ctx context.Context, id string) (func(), error) {
	lock := a.chat(id)
	select {
	case lock <- struct{}{}:
		return func() { <-lock }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// waitRig ends a person's jobs over their chats, some of which are being answered.
type waitRig struct {
	t        *testing.T
	d        *Dispatch
	turns    answering
	convs    fakeTaskConversations
	origins  fakeTaskOrigins
	recorder fakeConversationRecorder
	queue    queuedRuns
}

func newWaitRig(t *testing.T) *waitRig {
	rig := &waitRig{t: t, convs: fakeTaskConversations{
		listed: map[string]bool{"chat": true, "other": true, "main": true}, createID: "workplace",
	}}
	rig.queue.recorder = &rig.recorder
	handler := &fakeHandler{summary: "fatto"}
	rig.d = NewDispatch(map[TaskKind]Handler{KindReminder: handler, KindAgentJob: handler, KindMemoryTidy: handler, KindMailFollow: handler}, DispatchDeps{
		Store: &fakeCompleter{}, ConversationRecorder: &rig.recorder, RunNotices: &rig.queue,
		TaskConversations: &rig.convs, TaskOrigins: &rig.origins, Turns: &rig.turns,
	})
	return rig
}

func (r *waitRig) answer(chat string) (end func()) {
	r.t.Helper()
	end, free := r.turns.TryLockThread(r.t.Context(), chat)
	if !free {
		r.t.Fatalf("%s is being answered already", chat)
	}
	return end
}

// ends runs a job asked for in chat to its end.
func (r *waitRig) ends(kind TaskKind, chat, runID string) {
	r.t.Helper()
	if err := r.d.Dispatch(r.t.Context(), askedIn(kind, chat), &Claim{RunID: runID}); err != nil {
		r.t.Fatal(err)
	}
}

// stands checks what was written, in order, each as "chat run".
func (r *waitRig) stands(when string, want ...string) {
	r.t.Helper()
	synctest.Wait()
	r.recorder.mu.Lock()
	defer r.recorder.mu.Unlock()
	var got []string
	for _, turn := range r.recorder.appended {
		got = append(got, turn.conversationID+" "+strings.TrimPrefix(turn.deliveryKey, "run:"))
	}
	if !slices.Equal(got, want) {
		r.t.Errorf("%s: %q, want %q", when, got, want)
	}
}

// Results of a chat that is being answered stand after the answer, once each and in the order their
// jobs ended. Those jobs are over meanwhile, their notices queued, and another chat's result written.
func TestResultsStandAfterTheAnswerThatRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newWaitRig(t)
		end := rig.answer("chat")
		rig.ends(KindReminder, "chat", "run-1")
		rig.ends(KindAgentJob, "chat", "run-2")
		rig.ends(KindReminder, "other", "run-3")
		rig.ends(KindReminder, "chat", "run-4")
		rig.stands("during the answer", "other run-3")
		if want := []string{"id-1 run-1", "id-1 run-2", "id-1 run-3", "id-1 run-4"}; !slices.Equal(rig.queue.runs, want) {
			t.Errorf("the devices are told of %q, want %q", rig.queue.runs, want)
		}
		end()
		rig.stands("after it", "other run-3", "chat run-1", "chat run-2", "chat run-4")
		rig.answer("chat")()
	})
}

// An answer that does not end holds each result for an hour, and no longer.
func TestAResultDoesNotWaitForever(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newWaitRig(t)
		defer rig.answer("chat")()
		rig.ends(KindReminder, "chat", "run-1")
		time.Sleep(recordWait / 2)
		rig.ends(KindReminder, "chat", "run-2")
		time.Sleep(recordWait/2 - time.Second)
		rig.stands("before the first one's hour")
		time.Sleep(time.Second)
		rig.stands("at it", "chat run-1")
		time.Sleep(recordWait / 2)
		rig.stands("at the second one's", "chat run-1", "chat run-2")
	})
}

// Aura closing writes at once what waits, and what ends from then on.
func TestAuraClosingWritesWhatWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newWaitRig(t)
		defer rig.answer("chat")()
		rig.ends(KindReminder, "chat", "run-1")
		rig.ends(KindReminder, "chat", "run-2")
		began := time.Now()
		if err := rig.d.WriteWaiting(t.Context()); err != nil || time.Since(began) != 0 {
			t.Errorf("closing took %v, %v", time.Since(began), err)
		}
		rig.stands("closing", "chat run-1", "chat run-2")
		rig.ends(KindReminder, "chat", "run-3")
		rig.stands("closed", "chat run-1", "chat run-2", "chat run-3")
		if err := rig.d.WriteWaiting(t.Context()); err != nil {
			t.Error(err)
		}
	})
}

// A chat that is gone when its answer ends sends its results to the main one, where they wait for the
// answer that runs there. The run and the task say so, and a quiet job keeps the chat it works in.
func TestAResultWhoseChatWentDuringTheWaitIsInTheMainOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newWaitRig(t)
		end, endMain := rig.answer("chat"), rig.answer("main")
		rig.ends(KindReminder, "chat", "run-1")
		rig.ends(KindMemoryTidy, "", "run-2")
		synctest.Wait()
		rig.convs.listed["chat"] = false
		clear(rig.origins.set)
		clear(rig.origins.runs)
		end()
		rig.stands("while the main chat is answered")
		if rig.origins.set["task-1"] != "main" || rig.origins.runs["run-1"] != "main" {
			t.Errorf("the task is in %v and its run in %v", rig.origins.set, rig.origins.runs)
		}
		clear(rig.origins.set)
		endMain()
		rig.stands("after both", "main run-2", "main run-1")
		if len(rig.origins.set) != 0 {
			t.Errorf("a task moved again, to %v", rig.origins.set)
		}
	})
}

// A followed mail's notice is read from its line, so it is queued with it: once, however often the
// line waits, and never before.
func TestAFollowedMailIsQueuedWithItsLine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newWaitRig(t)
		end, endMain := rig.answer("chat"), rig.answer("main")
		rig.ends(KindMailFollow, "chat", "run-1")
		rig.ends(KindMailFollow, "main", "run-2")
		synctest.Wait()
		queued := func(when string, want ...string) {
			t.Helper()
			synctest.Wait()
			if !slices.Equal(rig.queue.runs, want) {
				t.Errorf("%s the devices are told of %q, want %q", when, rig.queue.runs, want)
			}
		}
		queued("during the answers")
		rig.convs.listed["chat"] = false
		end()
		queued("with the first line waiting again, in the main chat")
		endMain()
		rig.stands("after both", "main run-2", "main run-1")
		queued("after both", "id-1 run-2", "id-1 run-1")

		defer rig.answer("main")()
		rig.ends(KindMailFollow, "main", "run-3")
		if err := rig.d.WriteWaiting(t.Context()); err != nil {
			t.Error(err)
		}
		queued("with Aura closing", "id-1 run-2", "id-1 run-1", "id-1 run-3")
	})
}
