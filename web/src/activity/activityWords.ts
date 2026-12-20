import type { TFunction } from 'i18next';
import { taskName } from '../governance/taskName';
import type { ActivityRow } from './activityApi';

export type RowTone = 'ok' | 'failed' | 'attention' | 'neutral';

export function rowTone(row: ActivityRow): RowTone {
  if (row.status === 'completed') return 'ok';
  if (row.status === 'failed' || row.status === 'unknown_recovery') return 'failed';
  return 'neutral';
}

export function rowTitle(row: ActivityRow, t: TFunction): string {
  return taskName({ Kind: row.taskKind ?? '', Payload: row.taskPayload }, t);
}

/** What happened: the summary of a finished run, the error and the retries of a failed one. */
export function rowLine(row: ActivityRow, t: TFunction): string {
  if (row.status === 'running') return t('activity.running');
  if (row.status === 'unknown_recovery') return t('activity.interrupted');
  if (row.status !== 'failed') return row.summary ?? '';
  const attempts = row.attempts ?? 1;
  return [row.lastError ?? '', attempts > 1 ? t('activity.retries', { count: attempts }) : '']
    .filter((part) => part !== '')
    .join(' · ');
}
