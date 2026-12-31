//go:build db_integration

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/channels"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/swarm"
)

// saysFor is a model that answers each request with what it returns for it.
type saysFor func(req llm.Request) agenttest.FakeTurn

func (s saysFor) Stream(ctx context.Context, req llm.Request) (<-chan llm.Chunk, error) {
	return agenttest.NewFakeClient(s(req)).Stream(ctx, req)
}

// requestText is everything a request holds, as one text.
func requestText(req llm.Request) string {
	raw, _ := json.Marshal(req.Messages)
	return string(raw)
}

// jobChat is a chat that sends out background jobs, on the real queue, workers, runner and stores. A
// daemon is what boots leaves; booting again is a restart.
type jobChat struct {
	t      *testing.T
	ctx    context.Context
	homes  conversationRecorder
	pool   *pgxpool.Pool
	owner  string
	convID string
	jobs   *documents.PostgresIngestionJobStore
	pauses *askuser.Store
	queue  *steer.PostgresStore
	files  sendFileAssetAdapter
	runDir string
	// during runs in each call of the model's tool "meanwhile".
	during func()
	// inbox stands between the runner and the real inbox, when a test sets it before a boot.
	inbox func(runner.JobInbox) runner.JobInbox
	// workers is the model of the workers.
	workers llm.Client

	run      *runner.Runner
	delivery *swarm.DelegationDelivery
	loop     *swarm.DelegationClaimLoop
	runs     *agui.RunRegistry
	server   *agui.Server
	thread   *telegramThread
}

func newJobChat(t *testing.T) *jobChat {
	t.Helper()
	homes, pool, owner, convID := taskHomes(t)
	if err := conversations.InitEncoder(); err != nil {
		t.Fatal(err)
	}
	ctx := identityctx.WithIdentityID(t.Context(), owner)
	if err := homes.store.SetTitleIfNull(ctx, convID, "Offerta"); err != nil {
		t.Fatal(err)
	}
	return &jobChat{
		t: t, ctx: ctx, homes: homes, pool: pool, owner: owner, convID: convID, runDir: t.TempDir(),
		jobs: documents.NewPostgresIngestionJobStore(pool), pauses: askuser.New(pool),
		queue: steer.NewPostgresStore(pool, steer.Config{Max: 8, MaxBytes: 4096, SteerTTL: time.Minute}),
		files: sendFileAssetAdapter{svc: &assets.Service{Store: assets.NewStore(pool), Objects: objectstore.NewFake()}},
	}
}

// boots starts a daemon whose model answers with model.
func (c *jobChat) boots(model llm.Client) {
	c.t.Helper()
	reg := tools.NewRegistry()
	reg.Register(tools.TextResponse{})
	reg.Register(&tools.AskUser{})
	reg.Register(&tools.SendFile{Library: c.files, Assets: c.files})
	reg.Register(meanwhile(func() { c.during() }))
	reg.Register(makesFile{c.files})
	control := &tools.SwarmControl{}
	reg.Register(control)
	inbox := jobInboxOrNil(c.pool, c.queue, c.homes.store, tidyLocale{lang: locale.LangIT})
	if c.inbox != nil {
		inbox = c.inbox(inbox)
	}
	settings := llm.Config{Model: "test", ContextWindow: 1000000, MaxOutputTokens: 32768, TotalTimeoutSec: 120}
	c.run = runner.New(runner.Deps{
		Conv: c.homes.store, Pause: c.pauses, ResumeCommitter: runner.NewPoolResumeCommitter(c.pool, c.homes.store, c.pauses),
		Steer: c.queue, SteerHold: c.queue, Jobs: inbox, Registry: reg, RunDir: c.runDir,
		Paths: c.homes.store, Identity: identity.New(c.pool), CacheMetrics: memCacheMetricStore{}, ToolInvocations: memToolInvocationStore{}, PreviewCap: 4096,
		Client: model, LLM: settings,
	})
	c.homes.runner = c.run
	c.runs = agui.NewRunRegistry(agui.ServerConfig{RunDetach: true})
	c.t.Cleanup(c.runs.Close)
	chat := &chatEnv{pool: c.pool, conv: c.homes.store, run: c.run, steer: c.queue, pause: c.pauses}
	c.server = agui.NewServer(c.run, c.homes.store, agui.ServerConfig{RunDetach: true})
	c.server.SetRunRegistry(c.runs)
	c.server.SetSteerInbox(c.queue)
	c.server.SetJobControls(swarmJobControls(chat), tidyLocale{zone: "Europe/Rome"}.Location)
	control.Jobs = c.server
	c.thread = &telegramThread{run: c.run}
	others := channels.NewRegistry()
	others.Register(c.thread)
	if err := others.StartAll(c.ctx); err != nil {
		c.t.Fatal(err)
	}
	c.delivery = newDelegationDelivery(chat, others, c.server.ResumePendingSteer)
	c.loop = swarm.NewDelegationClaimLoop(c.jobs, c.delivery, newDelegationPauseCommitter(c.pool, c.pauses, c.jobs), c.owner,
		swarm.RunConfig{
			Client: c.workers, LLM: settings, ParentRegistry: reg, Controls: c.runs, Steer: c.queue,
			Cfg: config.Config{RunDir: c.runDir, ToolPreviewCap: 2048, SwarmChildIdleSec: 30},
		}, time.Minute)
	c.loop.RetryBackoff = time.Millisecond
}

// sendsOut is a swarm_spawn call of the chat.
func (c *jobChat) sendsOut(title string, goals ...string) {
	c.t.Helper()
	ctx, err := idempotency.WithWake(c.ctx, c.owner, c.convID, "test", "")
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := swarm.EnqueueDelegation(ctx, &swarm.DelegationEnqueuer{Store: c.jobs}, c.owner, goals,
		swarm.DelegationPayload{Title: title, ConversationID: c.convID, Depth: 1}); err != nil {
		c.t.Fatal(err)
	}
}

// work runs the workers until none has anything to do.
func (c *jobChat) work() {
	c.t.Helper()
	for {
		n, err := c.loop.ProcessOnce(c.ctx)
		c.loop.Wait()
		if err != nil {
			c.t.Fatal(err)
		}
		if n == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond) // the retries' backoff
	}
}

// wake is one pass of the coordinator, to the end of the answer it started. It returns how many jobs
// it found ended.
func (c *jobChat) wake() int {
	c.t.Helper()
	n, err := c.delivery.WakeEndedJobs(c.ctx, c.owner, 10)
	if err != nil {
		c.t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		if unlock, free := c.run.TryLockThread(c.ctx, c.convID); free {
			unlock()
			return n
		}
		if time.Now().After(deadline) {
			c.t.Fatal("the answer does not end")
		}
	}
}

// answered wakes until nothing is owed any more.
func (c *jobChat) answered() {
	c.t.Helper()
	for range 10 {
		if c.wake() == 0 {
			return
		}
	}
	c.t.Fatal("a job is still owed")
}

// write is a message of the person's, an operation of its own as every channel makes it.
func (c *jobChat) write(message string) {
	c.t.Helper()
	ctx, err := idempotency.WithWake(c.ctx, c.owner, c.convID, "test", message)
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := drainForPause(c.run.Turn(ctx, c.convID, &message)); err != nil {
		c.t.Error(err)
	}
}

// reads is the chat as its turns stand, a job's record as "[title]".
func (c *jobChat) reads() []string {
	c.t.Helper()
	turns := turnsOf(c.t, c.homes, c.owner, c.convID)
	for i, turn := range turns {
		if rest, ok := strings.CutPrefix(turn, `[Background job "`); ok {
			title, _, _ := strings.Cut(rest, `"`)
			turns[i] = "[" + title + "]"
		}
	}
	return turns
}

// count is a number read from the person's own rows.
func (c *jobChat) count(query string, args ...any) (n int) {
	c.t.Helper()
	if err := db.WithIdentityTxRaw(c.ctx, c.pool, c.owner, func(tx pgx.Tx) error {
		return tx.QueryRow(c.ctx, query, args...).Scan(&n)
	}); err != nil {
		c.t.Fatal(err)
	}
	return n
}

func (c *jobChat) exec(query string, args ...any) {
	c.t.Helper()
	if err := db.WithIdentityTxRaw(c.ctx, c.pool, c.owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(c.ctx, query, args...)
		return err
	}); err != nil {
		c.t.Fatal(err)
	}
}

// linksTelegram has the job's chat be the thread of a Telegram account of the person's.
func (c *jobChat) linksTelegram(account int64, thread string) {
	c.t.Helper()
	c.exec(`INSERT INTO aura.telegram_accounts (telegram_user_id, identity_id) VALUES ($1, $2)`, account, c.owner)
	c.convID = thread
	if err := c.homes.runner.EnsureConversation(c.ctx, thread); err != nil {
		c.t.Fatal(err)
	}
	if err := c.homes.store.SetTitleIfNull(c.ctx, thread, "Telegram"); err != nil {
		c.t.Fatal(err)
	}
}

// makesFile is a worker's tool that stores a file and delivers it, as its send_file does from its box.
type makesFile struct{ files sendFileAssetAdapter }

func (makesFile) Spec() tools.Spec {
	return tools.Spec{Name: "makes_file", Summary: "x", Parameters: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}}}`)}
}

func (m makesFile) Execute(ctx context.Context, raw json.RawMessage) (tools.ToolResult, error) {
	var args struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return tools.ToolResult{}, err
	}
	asset, err := m.files.svc.IngestAgentFile(ctx, assets.AgentIngestRequest{
		IdentityID: identityctx.IdentityID(ctx), ThreadID: tools.SessionIDFromContext(ctx), ToolCallID: tools.ToolCallIDFromContext(ctx),
		FileName: args.Name, MIMEType: "application/octet-stream", SizeBytes: int64(len(args.Name)), Reader: strings.NewReader(args.Name),
	})
	if err != nil {
		return tools.ToolResult{}, err
	}
	meta := tools.ToolResultMeta{"artifact": map[string]any{"asset_id": asset.ID, "filename": args.Name, "path": "/run/secret/" + args.Name}}
	return tools.ToolResult{Preview: "ok", Bytes: 2, Meta: &meta}, nil
}

// telegramThread is the chat's channel when the chat is a Telegram thread: it runs the turn it is
// given as the real one does (internal/channels/telegram), and counts what the chat was shown.
type telegramThread struct {
	run     *runner.Runner
	mine    string // the thread it owns
	answers int
	asked   []string
}

func (*telegramThread) Name() string                { return "telegram" }
func (*telegramThread) Start(context.Context) error { return nil }
func (*telegramThread) Stop(context.Context) error  { return nil }
func (*telegramThread) IsHealthy() bool             { return true }

func (c *telegramThread) AnswerJob(ctx context.Context, _, conversationID, fanoutKey string) (mine, started bool, err error) {
	if conversationID != c.mine {
		return false, false, nil
	}
	unlock, free := c.run.TryLockThread(ctx, conversationID)
	if !free {
		return true, false, nil
	}
	defer unlock()
	turn, ready, err := c.run.PreparePendingSteer(runner.WithThreadLockHeld(ctx), conversationID, fanoutKey)
	if err != nil || !ready {
		return true, false, err
	}
	c.answers++
	_, err = drainForPause(turn)
	return true, true, err
}

func (c *telegramThread) ShowPause(_ context.Context, _, conversationID, pauseToken string) (bool, error) {
	if conversationID != c.mine {
		return false, nil
	}
	c.asked = append(c.asked, pauseToken)
	return true, nil
}

var _ channels.JobChannel = (*telegramThread)(nil)

func newCall(name, args string) llm.ToolCall {
	return agenttest.MakeToolCall(uuid.NewString(), name, args)
}
