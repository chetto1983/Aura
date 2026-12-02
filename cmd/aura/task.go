// task subcommand dispatcher for `aura task {schedule|list|cancel|run_now|pause|resume|approve|runs|doctor}`
// (D-14 full triad CLI parity + D-17 doctor verb). Lives in package main alongside
// cmd/aura/main.go's switch case "task". It mirrors runWeb/runWebDoctor: a hand-parsed
// switch (no cobra — repo convention), config.LoadDB so no OPENROUTER_API_KEY is needed,
// human-readable output, sysexits codes. It makes EVERY scheduler grammar path
// operator-testable without an LLM (SC#1 + the chaos/smoke scripts).
//
// The schedule path uses the shipped cron.ParseSchedule (gronx.IsValid before persist,
// T-10-14) + DST-safe cron.NextRunAt, and scoring.ComputeTaskTier to route a
// destructive payload to pending_approval (D-27). Persistence is raw parameterized SQL
// over the pool (the status-aware INSERT + approve/runs/doctor aggregates that the
// 10-02 store does not yet expose) — never string-concatenated, T-10-01.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/scoring"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const taskUsage = "usage: aura task {schedule|list|cancel|run_now|pause|resume|approve|runs|doctor}"

func runTask(args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, taskUsage)
		os.Exit(exitUsage)
	}
	cfg := config.LoadDB()
	ctx := cliInvocationContext

	switch args[0] {
	case "schedule":
		taskSchedule(ctx, cfg, args[1:])
	case "list":
		taskList(ctx, cfg)
	case "cancel":
		taskCancel(ctx, cfg, args[1:])
	case "run_now":
		taskRunNow(ctx, cfg, args[1:])
	case "pause":
		taskPause(ctx, cfg, args[1:])
	case "resume":
		taskResume(ctx, cfg, args[1:])
	case "approve":
		taskApprove(ctx, cfg, args[1:])
	case "runs":
		taskRuns(ctx, cfg, args[1:])
	case "doctor":
		taskDoctor(ctx, cfg)
	default:
		fmt.Fprintf(os.Stderr, "aura task: unknown subcommand %q\n%s\n", args[0], taskUsage)
		os.Exit(exitUsage)
	}
}

// openTaskPool opens the runtime (aura_app) pool the task CLI operates against.
func openTaskPool(ctx context.Context, cfg *config.Config) *pgxpool.Pool {
	pool, err := db.Open(ctx, &cfg.DB)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aura task:", err)
		os.Exit(exitInfra)
	}
	return pool
}

// taskSchedule parses the full at|every|cron triad (D-14) plus --max-steps
// (amendment #19), validates via cron.ParseSchedule, computes the first fire and the
// risk tier, and inserts the row as active or pending_approval (D-27).
func taskSchedule(ctx context.Context, cfg *config.Config, args []string) {
	fs := flag.NewFlagSet("task schedule", flag.ExitOnError)
	cronExpr := fs.String("cron", "", "cron expression (5 fields), e.g. '30 9 * * 1-5'")
	at := fs.String("at", "", "one-shot RFC-3339 instant, e.g. 2030-01-01T09:30:00Z")
	every := fs.Int("every", 0, "recurring interval in minutes (minimum 5)")
	maxSteps := fs.Int("max-steps", 0, "agent step budget (kind=agent_job)")
	kind := fs.String("kind", "", "reminder|agent_job|backup_postgres")
	argsJSON := fs.String("args", "", "JSON payload, e.g. '{\"text\":\"...\"}'")
	notify := fs.String("notify", "", "none|whatsapp|email|stdout|telegram")
	telegramRecipients := fs.String("telegram-recipients", "", "with --notify=telegram: comma-separated Telegram user ids of linked accounts, or all")
	tz := fs.String("tz", defaultSchedulerTZ(), "IANA timezone for a cron schedule")
	_ = fs.Parse(args)

	if *kind == "" {
		fmt.Fprintln(os.Stderr, "aura task schedule: --kind is required")
		os.Exit(exitUsage)
	}
	// A CLI row has no review and no draft (decision 38).
	if *kind == string(cron.KindMessage) {
		fmt.Fprintln(os.Stderr, "aura task schedule: kind=message is scheduled from a conversation, where the operator reviews it")
		os.Exit(exitUsage)
	}
	if !cron.ValidNotifyRoute(*notify) {
		fmt.Fprintln(os.Stderr, "aura task schedule: --notify must be none|whatsapp|email|stdout|telegram")
		os.Exit(exitUsage)
	}
	scheduleKind, runAt := triadToSpec(*cronExpr, *at, *every)
	payload := payloadOrEmpty(*argsJSON)

	spec, err := cron.ParseSchedule(scheduleKind, *cronExpr, *every, runAt, *tz)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aura task schedule:", err)
		os.Exit(exitUsage)
	}
	next, err := cron.FirstFire(spec, time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "aura task schedule:", err)
		os.Exit(exitUsage)
	}

	tier := scoring.ComputeTaskTier(scoring.TaskArgs{Kind: *kind, ScheduleKind: scheduleKind, Payload: payload})
	status := "active"
	if scoring.GateRecommended(tier) {
		status = "pending_approval"
	}

	pool := openTaskPool(ctx, cfg)
	defer pool.Close()

	// Without this the INSERT omitted identity_id and took the column default 'local'
	// (migration 0009), which the dispatcher's origin gate reads as "no channel owns this
	// task" — so a CLI-scheduled reminder could never be delivered to Telegram or any
	// other channel, silently, no matter what --notify said. Resolve or refuse, the same
	// posture `aura memory` takes: writing a task under an identity that cannot receive it
	// is the failure this papers over.
	identityID, err := identityctx.OperatorIdentity(ctx, pool)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aura task schedule: cannot resolve the operator identity to own this task:", err)
		os.Exit(exitInfra)
	}
	recipients, err := cliTelegramRecipients(identityctx.WithIdentityID(ctx, identityID),
		taskTelegramAccounts{store: telegram.New(pool)}, *notify, *telegramRecipients)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aura task schedule:", err)
		os.Exit(exitUsage)
	}

	id := uuid.Must(uuid.NewV7()).String()
	if err := insertScheduledTask(ctx, pool, scheduledTaskRow{
		ID:           id,
		Kind:         *kind,
		ScheduleKind: scheduleKind,
		Spec:         spec,
		Payload:      payload,
		StepBudget:   *maxSteps,
		Status:       status,
		NextRunAt:    next,
		NotifyRoute:  *notify,
		IdentityID:   identityID,
		Recipients:   recipients,
	}); err != nil {
		fmt.Fprintln(os.Stderr, "aura task schedule:", err)
		os.Exit(exitInfra)
	}

	fmt.Printf("scheduled %s (kind=%s, schedule=%s, risk=%s, status=%s)\n", id, *kind, scheduleKind, tier, status)
	if status == "pending_approval" {
		fmt.Printf("awaiting approval — run: aura task approve %s\n", id)
	} else if !next.IsZero() {
		fmt.Printf("next run: %s\n", next.UTC().Format(time.RFC3339))
	}
}

// scheduledTaskRow is one row of aura.scheduler_tasks as the CLI writes it. It exists so
// the INSERT can be exercised without going through flag parsing and os.Exit — the bug it
// guards (identity_id absent from the column list, so every CLI task defaulted to 'local'
// and could never be delivered to a channel) was invisible to every test in this package.
type scheduledTaskRow struct {
	ID           string
	Kind         string
	ScheduleKind string
	Spec         cron.ScheduleSpec
	Payload      []byte
	StepBudget   int
	Status       string
	NextRunAt    time.Time
	NotifyRoute  string
	IdentityID   string
	// Recipients are the Telegram accounts a --notify=telegram task reaches (migration 0145).
	Recipients []int64
}

func insertScheduledTask(ctx context.Context, pool *pgxpool.Pool, row scheduledTaskRow) error {
	_, err := pool.Exec(ctx, `
		INSERT INTO aura.scheduler_tasks
			(id, kind, schedule_kind, cron_expr, every_minutes, run_at, tz, payload,
			 step_budget, status, next_run_at, notify_route, identity_id, telegram_recipients)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		row.ID, row.Kind, row.ScheduleKind,
		nullableText(row.Spec.CronExpr), nullableInt(row.Spec.EveryMinutes), nullableTime(row.Spec.RunAt),
		row.Spec.TZ, row.Payload, nullableInt(row.StepBudget), row.Status, nullableTime(row.NextRunAt),
		nullableText(row.NotifyRoute), row.IdentityID, row.Recipients)
	return err
}

// triadToSpec resolves exactly one of --cron/--at/--every to a schedule_kind. An
// over/under-specified triad is left for cron.ParseSchedule to reject with a clear
// message (a missing kind yields an empty schedule_kind → ErrInvalidScheduleKind).
func triadToSpec(cronExpr, at string, every int) (string, time.Time) {
	switch {
	case cronExpr != "":
		return "cron", time.Time{}
	case at != "":
		t, err := time.Parse(time.RFC3339, at)
		if err != nil {
			fmt.Fprintf(os.Stderr, "aura task schedule: --at must be RFC-3339: %v\n", err)
			os.Exit(exitUsage)
		}
		return "at", t.UTC()
	case every > 0:
		return "every", time.Time{}
	default:
		fmt.Fprintln(os.Stderr, "aura task schedule: exactly one of --cron/--at/--every is required")
		os.Exit(exitUsage)
		return "", time.Time{}
	}
}

// taskList renders active, paused and pending_approval tasks with next_run_at, flagging the
// awaiting-approval and paused rows (D-14/D-17 Claude's discretion format).
func taskList(ctx context.Context, cfg *config.Config) {
	pool := openTaskPool(ctx, cfg)
	defer pool.Close()

	rows, err := pool.Query(ctx, `
		SELECT id, kind, schedule_kind, status, next_run_at, COALESCE(paused_reason, ''), consecutive_failures
		FROM aura.scheduler_tasks
		WHERE status IN ('active', 'pending_approval', 'paused')
		ORDER BY next_run_at ASC NULLS LAST, id ASC`)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aura task list:", err)
		os.Exit(exitInfra)
	}
	defer rows.Close()

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "ID\tKIND\tSCHEDULE\tSTATUS\tNEXT_RUN")
	n := 0
	for rows.Next() {
		var id, kind, schedKind, status, pausedReason string
		var failures int
		var next *time.Time
		if err := rows.Scan(&id, &kind, &schedKind, &status, &next, &pausedReason, &failures); err != nil {
			fmt.Fprintln(os.Stderr, "aura task list:", err)
			os.Exit(exitInfra)
		}
		flag := status
		if status == "pending_approval" {
			flag = "pending_approval [awaiting approval]"
		} else if status == "paused" && pausedReason == cron.PausedByFailures {
			flag = fmt.Sprintf("paused [after %d failed runs]", failures)
		} else if status == "active" && next == nil {
			// An active task with no next fire can never be selected by the tick
			// (DueTasks filters next_run_at <= now). Surface it so an operator can
			// run_now or cancel it rather than wonder why it never fires (WR-01).
			flag = "active [unschedulable]"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", id, kind, schedKind, flag, fmtTimePtr(next))
		n++
	}
	if err := rows.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "aura task list:", err)
		os.Exit(exitInfra)
	}
	_ = w.Flush()
	if n == 0 {
		fmt.Println("no scheduled tasks")
	}
}

func taskCancel(ctx context.Context, cfg *config.Config, args []string) {
	id := requireID("cancel", args)
	pool := openTaskPool(ctx, cfg)
	defer pool.Close()
	store := cron.New(pool)
	// A message task's draft is declined before the task is cancelled (decision 15).
	if task, err := store.GetTask(ctx, id); err == nil && task.Kind == cron.KindMessage {
		if err := messagedrafts.NewStore(pool).DeclineForTask(ctx, task.IdentityID, id); err != nil {
			fmt.Fprintln(os.Stderr, "aura task cancel: decline its message:", err)
			os.Exit(exitInfra)
		}
	}
	if err := store.CancelTask(ctx, id); err != nil {
		fmt.Fprintln(os.Stderr, "aura task cancel:", err)
		os.Exit(exitInfra)
	}
	fmt.Printf("cancelled %s\n", id)
}

// taskRunNow flips an active task's next_run_at to now() so the next tick claims it
// immediately. A pending_approval task is refused (D-13: approval is the only path
// out of pending_approval; run_now must not bypass it).
func taskRunNow(ctx context.Context, cfg *config.Config, args []string) {
	id := requireID("run_now", args)
	pool := openTaskPool(ctx, cfg)
	defer pool.Close()

	tag, err := pool.Exec(ctx, `
		UPDATE aura.scheduler_tasks
		SET next_run_at = now(), updated_at = now()
		WHERE id = $1 AND status = 'active' AND kind <> 'message'`, id)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aura task run_now:", err)
		os.Exit(exitInfra)
	}
	if tag.RowsAffected() == 0 {
		fmt.Fprintf(os.Stderr, "aura task run_now: %s is not an active task (pending_approval, paused or cancelled tasks cannot be run, nor a scheduled message)\n", id)
		os.Exit(exitUsage)
	}
	fmt.Printf("queued %s to run on the next tick\n", id)
}

// taskPause stops an active task from firing until `aura task resume`. The database backup
// and system sweeps are never paused, the same rule as the cockpit and the agent.
func taskPause(ctx context.Context, cfg *config.Config, args []string) {
	id := requireID("pause", args)
	pool := openTaskPool(ctx, cfg)
	defer pool.Close()
	store := cron.New(pool)
	requirePausable(ctx, store, "pause", id)
	if err := store.PauseTask(ctx, id); err != nil {
		if errors.Is(err, cron.ErrTaskNotFound) {
			fmt.Fprintf(os.Stderr, "aura task pause: %s is not active, so it cannot be paused\n", id)
			os.Exit(exitUsage)
		}
		fmt.Fprintln(os.Stderr, "aura task pause:", err)
		os.Exit(exitInfra)
	}
	fmt.Printf("paused %s\n", id)
}

// taskResume reactivates a paused task at its next fire from now, so the windows it missed
// while paused are not replayed.
func taskResume(ctx context.Context, cfg *config.Config, args []string) {
	id := requireID("resume", args)
	pool := openTaskPool(ctx, cfg)
	defer pool.Close()
	store := cron.New(pool)
	requirePausable(ctx, store, "resume", id)
	next, err := store.ResumeTask(ctx, id, time.Now())
	if errors.Is(err, cron.ErrTaskNotFound) {
		fmt.Fprintf(os.Stderr, "aura task resume: %s is not paused, so it cannot be resumed\n", id)
		os.Exit(exitUsage)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "aura task resume:", err)
		os.Exit(exitCodeFor(err))
	}
	fmt.Printf("resumed %s, next run %s\n", id, next.UTC().Format(time.RFC3339))
}

// requirePausable exits unless the task exists and is of a kind that may be paused.
func requirePausable(ctx context.Context, store *cron.Store, verb, id string) {
	task, err := store.GetTask(ctx, id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "aura task %s: %v\n", verb, err)
		os.Exit(exitCodeFor(err))
	}
	if !cron.IsPausableKind(task.Kind) {
		fmt.Fprintf(os.Stderr, "aura task %s: %s is a %s task, which cannot be paused\n", verb, id, task.Kind)
		os.Exit(exitUsage)
	}
}

// exitCodeFor maps a task-state miss to a usage error and anything else to an infra error.
func exitCodeFor(err error) int {
	if errors.Is(err, cron.ErrTaskNotFound) || errors.Is(err, cron.ErrResumePastOneShot) || errors.Is(err, cron.ErrResumeNeedsReapproval) {
		return exitUsage
	}
	return exitInfra
}

// taskApprove is the only transition out of pending_approval (T-10-13). It flips
// status to active so the gated task can fire.
func taskApprove(ctx context.Context, cfg *config.Config, args []string) {
	id := requireID("approve", args)
	pool := openTaskPool(ctx, cfg)
	defer pool.Close()

	if err := cron.New(pool).ApproveTask(ctx, id); err != nil {
		if errors.Is(err, cron.ErrTaskNotFound) {
			fmt.Fprintf(os.Stderr, "aura task approve: %s is not awaiting approval (a scheduled message is approved from its message card)\n", id)
			os.Exit(exitUsage)
		}
		fmt.Fprintln(os.Stderr, "aura task approve:", err)
		os.Exit(exitInfra)
	}
	fmt.Printf("approved %s (now active)\n", id)
}

// taskRuns lists the agent_job_runs audit ledger, optionally filtered by --task.
func taskRuns(ctx context.Context, cfg *config.Config, args []string) {
	fs := flag.NewFlagSet("task runs", flag.ExitOnError)
	taskFilter := fs.String("task", "", "filter by task id")
	limit := fs.Int("limit", 20, "max rows")
	_ = fs.Parse(args)

	pool := openTaskPool(ctx, cfg)
	defer pool.Close()

	var rows pgx.Rows
	var err error
	if *taskFilter != "" {
		rows, err = pool.Query(ctx, `
			SELECT id, task_id, status, started_at, completed_at, summary, last_error
			FROM aura.agent_job_runs WHERE task_id = $1
			ORDER BY started_at DESC LIMIT $2`, *taskFilter, *limit)
	} else {
		rows, err = pool.Query(ctx, `
			SELECT id, task_id, status, started_at, completed_at, summary, last_error
			FROM aura.agent_job_runs
			ORDER BY started_at DESC LIMIT $1`, *limit)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "aura task runs:", err)
		os.Exit(exitInfra)
	}
	defer rows.Close()

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "RUN_ID\tTASK_ID\tSTATUS\tSTARTED\tCOMPLETED")
	n := 0
	for rows.Next() {
		var id, taskID, status string
		var started time.Time
		var completed *time.Time
		var summary, lastErr *string
		if err := rows.Scan(&id, &taskID, &status, &started, &completed, &summary, &lastErr); err != nil {
			fmt.Fprintln(os.Stderr, "aura task runs:", err)
			os.Exit(exitInfra)
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", id, taskID, status, started.UTC().Format(time.RFC3339), fmtTimePtr(completed))
		n++
	}
	if err := rows.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "aura task runs:", err)
		os.Exit(exitInfra)
	}
	_ = w.Flush()
	if n == 0 {
		fmt.Println("no runs recorded")
	}
}

// taskDoctor reports scheduler health against PG (D-17): the freshest tick proxy
// (max next_run_at vs now), due-task count, in-flight runs, and the staleness of the
// oldest running run's heartbeat. config.LoadDB() means no OPENROUTER_API_KEY is
// needed. Exit 0 on a healthy read, 71 on an infra fault.
func taskDoctor(ctx context.Context, cfg *config.Config) {
	pool := openTaskPool(ctx, cfg)
	defer pool.Close()

	var activeCount, pendingCount, dueCount, unschedulableCount int
	if err := pool.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE status = 'active'),
			count(*) FILTER (WHERE status = 'pending_approval'),
			count(*) FILTER (WHERE status = 'active' AND next_run_at <= now()),
			count(*) FILTER (WHERE status = 'active' AND next_run_at IS NULL)
		FROM aura.scheduler_tasks`).Scan(&activeCount, &pendingCount, &dueCount, &unschedulableCount); err != nil {
		fmt.Fprintln(os.Stderr, "aura task doctor:", err)
		os.Exit(exitInfra)
	}

	var inFlight int
	var oldestHeartbeat *time.Time
	if err := pool.QueryRow(ctx, `
		SELECT count(*), min(last_heartbeat_at)
		FROM aura.agent_job_runs WHERE status = 'running'`).Scan(&inFlight, &oldestHeartbeat); err != nil {
		fmt.Fprintln(os.Stderr, "aura task doctor:", err)
		os.Exit(exitInfra)
	}

	var nextRun *time.Time
	if err := pool.QueryRow(ctx, `
		SELECT min(next_run_at) FROM aura.scheduler_tasks WHERE status = 'active'`).Scan(&nextRun); err != nil {
		fmt.Fprintln(os.Stderr, "aura task doctor:", err)
		os.Exit(exitInfra)
	}

	fmt.Printf("active tasks:        %d\n", activeCount)
	fmt.Printf("pending approval:    %d\n", pendingCount)
	fmt.Printf("due now:             %d\n", dueCount)
	if unschedulableCount > 0 {
		// Active rows with a NULL next_run_at the tick can never select (WR-01): a
		// real fault worth flagging — run_now or cancel them.
		fmt.Printf("unschedulable:       %d (active, next_run_at IS NULL)\n", unschedulableCount)
	}
	fmt.Printf("next run at:         %s\n", fmtTimePtr(nextRun))
	fmt.Printf("in-flight runs:      %d\n", inFlight)
	if oldestHeartbeat != nil {
		fmt.Printf("oldest heartbeat:    %s (%s ago)\n", oldestHeartbeat.UTC().Format(time.RFC3339), time.Since(*oldestHeartbeat).Round(time.Second))
	} else {
		fmt.Printf("oldest heartbeat:    — (no running jobs)\n")
	}
	fmt.Println("status: OK")
}

// --- helpers ---

func requireID(action string, args []string) string {
	if len(args) < 1 || args[0] == "" {
		fmt.Fprintf(os.Stderr, "usage: aura task %s <id>\n", action)
		os.Exit(exitUsage)
	}
	if _, err := uuid.Parse(args[0]); err != nil {
		fmt.Fprintf(os.Stderr, "aura task %s: %q is not a valid task id\n", action, args[0])
		os.Exit(exitUsage)
	}
	return args[0]
}

func payloadOrEmpty(s string) []byte {
	if s == "" {
		return []byte("{}")
	}
	if !json.Valid([]byte(s)) {
		fmt.Fprintln(os.Stderr, "aura task schedule: --args must be valid JSON")
		os.Exit(exitUsage)
	}
	return []byte(s)
}

func defaultSchedulerTZ() string {
	if tz := os.Getenv("AURA_SCHEDULER_TZ"); tz != "" {
		return tz
	}
	return "Europe/Rome"
}

func nullableText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nullableInt(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}

func nullableTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func fmtTimePtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "—"
	}
	return t.UTC().Format(time.RFC3339)
}
