import { payloadText, payloadTitle } from '../governance/schedulerPayload';
import type { SchedulerRun, SchedulerTask } from '../governance/schedulerApi';
import type { OpenedTask } from './scheduledTaskSheetContext';

// What a task's sheet shows of its state, and what it offers: only what the routes allow of the
// task as it is, so no control on it is there to be refused.

/** What the person asked for, as the card says it; empty for a task with no words of its own.
 *  A message's row is named by its title alone: its stored words are the ones first asked, which
 *  the person may have corrected on its card. */
export function askedName(task: Pick<SchedulerTask, 'Kind' | 'Payload'>): string {
  const words = task.Kind === 'message' ? '' : payloadText(task.Kind, task.Payload);
  return payloadTitle(task.Payload) || words;
}

/** What the list route holds: what a person schedules and can cancel. */
const LISTED = ['reminder', 'agent_job', 'message'];

/** The panel's row as its sheet takes it, undefined for a kind that has no sheet. The memory
 *  tidy is not listed, so its sheet shows the row the panel holds. */
export function openedFrom(task: SchedulerTask): OpenedTask | undefined {
  const tidy = task.Kind === 'memory_tidy';
  if (!tidy && !LISTED.includes(task.Kind)) return undefined;
  return {
    ...(tidy ? { row: task } : {}),
    taskId: task.ID,
    name: askedName(task),
    kind: task.Kind,
    ...(task.ScheduleKind === 'at' ? { at: task.RunAt } : {}),
  };
}

export interface TaskControls {
  readonly finished: boolean;
  /** The switch's position, undefined where there is no switch. */
  readonly on?: boolean;
  readonly run: boolean;
  readonly remove: boolean;
}

const NOTHING: TaskControls = { finished: false, run: false, remove: false };

export function controlsOf(
  task: SchedulerTask,
  runs: readonly SchedulerRun[] | undefined,
  now: number,
): TaskControls {
  const oneShot = task.ScheduleKind === 'at';
  const mine = LISTED.includes(task.Kind);
  // A one-shot that fired stays listed, with no next run, until the scheduler deletes it. One
  // that left no run may never have fired, and keeps its row: it can still be deleted.
  if (oneShot && task.Status === 'active' && !(Date.parse(task.NextRunAt) > 0)) {
    const ran = runs?.length && !runs.some((run) => run.Status === 'running');
    return { ...NOTHING, finished: Boolean(ran), remove: mine && runs?.length === 0 };
  }
  if (task.Kind === 'message') return { ...NOTHING, remove: true };
  if (task.Kind !== 'reminder' && task.Kind !== 'agent_job') return NOTHING;
  if (task.Status === 'active') return { finished: false, on: true, run: true, remove: true };
  // The server resumes neither a task paused for its consent nor a one-shot whose time passed.
  const resumable =
    task.Status === 'paused' &&
    task.PausedReason !== 'consent' &&
    !(oneShot && Date.parse(task.RunAt) <= now);
  return { ...NOTHING, ...(resumable ? { on: false } : {}), remove: true };
}

/** What became of a task that is no longer listed. A one-shot is deleted by the scheduler once it
 *  ran, so one whose time has passed, or that was just asked to run, ran; any other was deleted. */
export function goneWord(
  task: OpenedTask,
  askedToRun: boolean,
  now: number,
): 'finished' | 'deleted' {
  return task.at !== undefined && (askedToRun || Date.parse(task.at) <= now)
    ? 'finished'
    : 'deleted';
}
