import type { ActivityRow } from './activityApi';
import type { RowTone } from './activityWords';

// A background job's state in words and tone. A state this table does not know reads as running.

const RUNNING = { key: 'activity.job.state.running', tone: 'neutral' } as const;

const STATES: Readonly<Record<string, { readonly key: string; readonly tone: RowTone }>> = {
  running: RUNNING,
  waiting: { key: 'activity.job.state.waiting', tone: 'attention' },
  done: { key: 'activity.job.state.done', tone: 'ok' },
  failed: { key: 'activity.job.state.failed', tone: 'failed' },
  stopped: { key: 'activity.job.state.stopped', tone: 'neutral' },
};

export function jobState(row: ActivityRow) {
  return STATES[row.status ?? ''] ?? RUNNING;
}

export function isUnfinished(row: ActivityRow): boolean {
  return row.status === 'running' || row.status === 'waiting';
}
