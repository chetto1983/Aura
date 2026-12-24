// The scheduled tasks' data layer (/api/governance/scheduler*). A non-200, 401 included, throws.

import { getJSON, sendJSON } from '../api/json';

export const GOV_SCHEDULER_PATH = '/api/governance/scheduler';

/** One scheduler task (GET /api/governance/scheduler). Identity-linkage fields stay
 * server-side; the payload does NOT — it is the sentence the operator dictated, and hiding it
 * made the board unreadable until the task fired (2026-09-07). */
export interface SchedulerTask {
  readonly ID: string;
  readonly Kind: string;
  readonly ScheduleKind: string;
  readonly CronExpr: string;
  readonly EveryMinutes: number;
  readonly RunAt: string;
  readonly TZ: string;
  readonly StepBudget: number;
  readonly Status: string;
  readonly NextRunAt: string;
  readonly NotifyRoute: string;
  readonly CreatedAt: string;
  readonly UpdatedAt: string;
  readonly Payload?: unknown;
  /** Why a paused task stopped: 'operator', 'failures' when the scheduler paused it after
   * repeated failed runs, or 'identity_deactivated' when its identity was deactivated. Absent
   * unless Status is 'paused'. */
  readonly PausedReason?: string;
  /** Failed runs in a row since the last success; the count that triggered a 'failures' pause. */
  readonly ConsecutiveFailures: number;
}

/** One scheduler run-history row (GET /api/governance/scheduler/{id}/runs). */
export interface SchedulerRun {
  readonly ID: string;
  readonly TaskID: string;
  readonly Status: string;
  readonly StepBudget: number;
  readonly StartedAt: string;
  readonly LastHeartbeatAt: string;
  readonly CompletedWithHash: string;
  readonly Summary: string;
  readonly LastError: string;
  readonly MissedSince: string;
  readonly CompletedAt: string;
}

/** GET /api/governance/scheduler — the active scheduled tasks. */
export async function fetchSchedulerTasks(): Promise<readonly SchedulerTask[]> {
  const body = await getJSON<{ tasks?: readonly SchedulerTask[] }>(GOV_SCHEDULER_PATH);
  return body.tasks ?? [];
}

/** GET /api/governance/scheduler/{id}/runs — the paginated, newest-first run history for one
 * task. limit/offset drive the Show-more pagination (default page 25). */
export async function fetchSchedulerRuns(
  taskId: string,
  limit: number,
  offset: number,
): Promise<readonly SchedulerRun[]> {
  const params = new URLSearchParams({ limit: String(limit), offset: String(offset) });
  const body = await getJSON<{ runs?: readonly SchedulerRun[] }>(
    `${GOV_SCHEDULER_PATH}/${encodeURIComponent(taskId)}/runs?${params.toString()}`,
  );
  return body.runs ?? [];
}

// === GOV-03 scheduler write surface (run / pause / resume / cancel / reschedule) ===
// Owner verbs over a scheduled task, each behind RequireCapability(governance.write). A
// non-200 THROWS `Error("HTTP <n>")` so the row surfaces a visible error, never a silent
// no-op: 403 = a system-seeded sweep, or a backup delete or pause, 404 = gone, 409 = wrong
// status (e.g. pause on an already-paused task), 400 = an invalid reschedule grammar.

/** POST /api/governance/scheduler/{id}/run — run an active task now (next fire → now). */
export async function runSchedulerTask(id: string): Promise<void> {
  await sendJSON<unknown>('POST', `${GOV_SCHEDULER_PATH}/${encodeURIComponent(id)}/run`);
}

/** POST /api/governance/scheduler/{id}/pause — stop an active task from firing until resumed. */
export async function pauseSchedulerTask(id: string): Promise<void> {
  await sendJSON<unknown>('POST', `${GOV_SCHEDULER_PATH}/${encodeURIComponent(id)}/pause`);
}

/** POST /api/governance/scheduler/{id}/resume — reactivate a paused task; its next fire is
 * recomputed from now, so missed windows are not replayed. */
export async function resumeSchedulerTask(id: string): Promise<void> {
  await sendJSON<unknown>('POST', `${GOV_SCHEDULER_PATH}/${encodeURIComponent(id)}/resume`);
}

/** DELETE /api/governance/scheduler/{id} — cancel a task (soft, status='cancelled'). */
export async function cancelSchedulerTask(id: string): Promise<void> {
  await sendJSON<unknown>('DELETE', `${GOV_SCHEDULER_PATH}/${encodeURIComponent(id)}`);
}

/** The reschedule/re-payload request (PATCH /api/governance/scheduler/{id}). An omitted
 * payload keeps the task's current one; notify '' resets to the default route. */
export interface SchedulerEditRequest {
  readonly schedule_kind: string;
  readonly cron?: string;
  readonly at?: string;
  readonly every_minutes?: number;
  readonly tz?: string;
  readonly payload?: unknown;
  readonly notify?: string;
}

/** PATCH /api/governance/scheduler/{id} — reschedule + re-payload a user task. A bad grammar
 * throws `Error("HTTP 400")`; a task no longer editable throws `Error("HTTP 409")`. */
export async function editSchedulerTask(id: string, req: SchedulerEditRequest): Promise<void> {
  await sendJSON<unknown>('PATCH', `${GOV_SCHEDULER_PATH}/${encodeURIComponent(id)}`, req);
}
