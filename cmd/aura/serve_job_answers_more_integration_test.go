//go:build db_integration

package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/push"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/swarm"
)

// deviceOf turns the notifications on in a browser of the person's.
func deviceOf(t *testing.T, pool *pgxpool.Pool, owner string) *push.Store {
	t.Helper()
	devices, err := push.New(pool, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devices.Save(identityctx.WithIdentityID(t.Context(), owner), owner, push.Device{
		ID: uuid.NewString(), Endpoint: "https://fcm.googleapis.com/fcm/send/" + uuid.NewString(), Origin: "https://aura.example.it",
		P256dh: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), Auth: base64.RawURLEncoding.EncodeToString(make([]byte, 16)),
	}, false); err != nil {
		t.Fatal(err)
	}
	return devices
}

// notices are the jobs the person's phone is still to be told of.
func (c *jobChat) notices() []string {
	c.t.Helper()
	rows, err := c.pool.Query(c.ctx, `SELECT ref::text FROM aura.push_notices WHERE identity_id = $1 AND kind = 'job'`, c.owner)
	if err != nil {
		c.t.Fatal(err)
	}
	defer rows.Close()
	var refs []string
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			c.t.Fatal(err)
		}
		refs = append(refs, ref)
	}
	return refs
}

// The phone is told of a job once, when its answer is in the chat and not before, however often the
// coordinator looks and whatever stood in for the answer; the notice opens that chat. How it is sent,
// and when it is not, is internal/push's TestAJobIsToldOnce.
func TestAFinishedJobTellsThePhone(t *testing.T) {
	c := newJobChat(t)
	deviceOf(t, c.pool, c.owner)
	c.workers = workersSay(map[string]string{"prezzi": "Rossi costa 12 €", "sconti": "Rossi sconta il 5%"})
	c.boots(agenttest.NewFakeClient(agenttest.TextChunks("stop", "Rossi chiede 12 €."), agenttest.TextChunks("stop", "Non ha funzionato.")))
	reader := scheduledRuns{jobs: c.jobs, runs: cron.New(c.pool), conversations: c.homes, telegram: telegram.New(c.pool)}
	told := func(want push.RunKind) {
		t.Helper()
		if refs := c.notices(); len(refs) != 0 {
			t.Errorf("the phone is told of %v before the answer", refs)
		}
		c.answered()
		c.answered()
		refs := c.notices()
		if len(refs) != 1 {
			t.Fatalf("%d notices, want one", len(refs))
		}
		if got, err := reader.Job(c.ctx, c.owner, refs[0]); err != nil || got != (push.RunNotice{ConversationID: c.convID, Kind: want}) {
			t.Errorf("the notice reads %+v, %v", got, err)
		}
		if got, err := reader.Job(t.Context(), uuid.NewString(), refs[0]); err != nil || got != (push.RunNotice{}) {
			t.Errorf("another person reads %+v, %v", got, err)
		}
		if _, err := c.pool.Exec(c.ctx, `DELETE FROM aura.push_notices WHERE identity_id = $1`, c.owner); err != nil {
			t.Fatal(err)
		}
	}
	// One of its two parts did not work: the job did.
	c.sendsOut("Prezzi", "prezzi", "sconti", "nessuno lo sa")
	c.work()
	told(push.JobFinished)
	c.sendsOut("Voli", "nemmeno questo")
	c.work()
	told(push.JobFailed)
}

// A worker that needs the person asks with its card and nothing else: no turn and no steer, in the
// chat or on Telegram, where the card is shown. The answer goes to the worker, which ends its job.
func TestWorkerQuestionIsOnlyItsCard(t *testing.T) {
	c := newJobChat(t)
	heard := false
	c.workers = saysFor(func(req llm.Request) agenttest.FakeTurn {
		if heard = strings.Contains(requestText(req), "il nuovo"); heard {
			return agenttest.TextChunks("stop", "Col listino nuovo costa 12 €")
		}
		return agenttest.ToolCallTurn(newCall("ask_user", `{"question":"Quale listino?","kind":"clarification"}`))
	})
	account := time.Now().UnixNano()
	c.linksTelegram(account, telegram.ThreadConversationID(account))
	c.boots(agenttest.NewFakeClient(agenttest.TextChunks("stop", "Costa 12 €.")))
	c.thread.mine = c.convID
	c.sendsOut("Prezzi", "prezzi")
	c.work()

	pending, err := c.run.PendingFor(c.ctx, c.convID)
	if err != nil || len(pending) != 1 || pending[0].Question != "Quale listino?" {
		t.Fatalf("cards %+v, %v", pending, err)
	}
	if !slices.Equal(c.thread.asked, []string{pending[0].Token}) {
		t.Errorf("Telegram showed %v, want the card", c.thread.asked)
	}
	queued := c.count(`SELECT count(*) FROM aura.steer_queue WHERE conversation_id = $1`, c.convID)
	if turns := c.reads(); len(turns) != 0 || queued != 0 || c.wake() != 0 {
		t.Errorf("beside the card stand the turns %q and %d queued rows", turns, queued)
	}

	if directive, err := c.run.SubmitAnswer(c.ctx, pending[0].Token, runner.ResponseInput{Action: askuser.ActionAccept, Content: "il nuovo"}); err != nil || directive.Outcome != runner.OutcomeApproved {
		t.Fatalf("directive %+v, %v", directive, err)
	}
	if n, err := swarm.NewDelegationResumeObserver(c.jobs).ProcessOnce(c.ctx, c.owner, 10); err != nil || n != 1 {
		t.Fatalf("%d workers go on, %v", n, err)
	}
	c.work()
	if !heard {
		t.Error("the worker did not hear the answer")
	}
	c.answered()
	wantsTurns(t, "at the end", c.reads(), []string{"[Prezzi]", "Costa 12 €."})
}

// A question nobody answered in time is a part that did not work: the job's answer says so, and no
// line of its own names a worker in the chat.
func TestAnUnansweredWorkersQuestionFailsItsJob(t *testing.T) {
	c := newJobChat(t)
	c.workers = saysFor(func(llm.Request) agenttest.FakeTurn {
		return agenttest.ToolCallTurn(newCall("ask_user", `{"question":"Quale listino?","kind":"clarification"}`))
	})
	client := agenttest.NewFakeClient(agenttest.TextChunks("stop", "Mi serviva il listino. Riprovo?"))
	c.boots(client)
	c.sendsOut("Prezzi", "prezzi")
	c.work()
	sweep := runner.WorkerPauseSweepDeps{
		Lister:  workerPauseListerAdapter{store: c.jobs},
		Expirer: runner.NewPoolWorkerPauseExpirer(c.pool, c.pauses, workerPauseQueueAdapter{store: c.jobs}),
	}
	for _, want := range []int{1, 0} {
		if n, err := c.run.ExpireWorkerPauses(c.ctx, sweep, c.owner, time.Now().Add(time.Hour), time.Minute, 10); err != nil || n != want {
			t.Fatalf("%d questions expired, %v; want %d", n, err, want)
		}
	}
	if turns := c.reads(); len(turns) != 0 {
		t.Errorf("the expiry wrote %q", turns)
	}
	c.answered()
	wantsTurns(t, "at the end", c.reads(), []string{"[Prezzi]", "Mi serviva il listino. Riprovo?"})
	if text := requestText(client.LastRequest()); !strings.Contains(text, "never answered: Quale listino?") || !strings.Contains(text, "ask whether to try again") {
		t.Errorf("the model reads %s", text)
	}
}

// A chat deleted before its job ended takes the job's result with it: nobody is answered, nothing is
// owed any more, and the phone is told nothing.
func TestAJobOfADeletedChatIsLetGo(t *testing.T) {
	c := newJobChat(t)
	deviceOf(t, c.pool, c.owner)
	c.workers = workersSay(map[string]string{"prezzi": "Rossi costa 12 €"})
	client := agenttest.NewFakeClient()
	c.boots(client)
	c.sendsOut("Prezzi", "prezzi")
	if n, err := c.run.DeleteConversationLifecycle(c.ctx, c.owner, c.convID); err != nil || n != 1 {
		t.Fatalf("deleted %d chats, %v", n, err)
	}
	c.work()
	c.answered()
	if refs := c.notices(); len(refs) != 0 || client.CallCount() != 0 {
		t.Errorf("the phone is told of %v after %d model calls, want nothing", refs, client.CallCount())
	}
}

// Wakes that race for one ended job give it one answer, and the phone is told once.
func TestWakesThatRaceAnswerOnce(t *testing.T) {
	c := newJobChat(t)
	deviceOf(t, c.pool, c.owner)
	c.workers = workersSay(map[string]string{"prezzi": "Rossi costa 12 €"})
	client := agenttest.NewFakeClient(agenttest.TextChunks("stop", "Rossi chiede 12 €."))
	c.boots(client)
	c.sendsOut("Prezzi", "prezzi")
	c.work()
	var wakes sync.WaitGroup
	for range 8 {
		wakes.Go(func() {
			if _, err := c.delivery.WakeEndedJobs(c.ctx, c.owner, 10); err != nil {
				t.Error(err)
			}
		})
	}
	wakes.Wait()
	c.answered()
	wantsTurns(t, "after eight wakes", c.reads(), []string{"[Prezzi]", "Rossi chiede 12 €."})
	if refs := c.notices(); len(refs) != 1 || client.CallCount() != 1 {
		t.Errorf("the phone is told of %v after %d model calls, want one of each", refs, client.CallCount())
	}
}
