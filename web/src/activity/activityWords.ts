import type { TFunction } from 'i18next';
import { taskName } from '../governance/taskName';
import type { ActivityRow } from './activityApi';

export type RowTone = 'ok' | 'failed' | 'attention' | 'neutral';

const SCOPE_KEY: Readonly<Record<string, string>> = {
  once: 'activity.approval.once',
  session: 'activity.approval.session',
  always: 'activity.approval.always',
};

/** An approval's words as i18n keys: the title's word, the line's parts, and the tone. */
interface ApprovalWords {
  readonly word: string;
  readonly line: readonly string[];
  readonly tone: RowTone;
}

const NEVER_RAN: ApprovalWords = {
  word: 'activity.approval.expired',
  line: ['activity.approval.notRun'],
  tone: 'neutral',
};

// Only an accept records a scope, so a scope tells an accepted card from one closed unanswered:
// a new message closes a pending card as not_run too, and that one was never approved.
function approvalWords(row: ActivityRow): ApprovalWords {
  const accepted = (row.scope ?? '') !== '';
  const scope = SCOPE_KEY[row.scope ?? ''];
  const scopeLine = scope === undefined ? [] : [scope];
  switch (row.status) {
    case 'accepted':
    case 'done':
      return { word: 'activity.approval.accepted', line: scopeLine, tone: 'ok' };
    case 'running':
      return {
        word: 'activity.approval.accepted',
        line: [...scopeLine, 'activity.approval.running'],
        tone: 'neutral',
      };
    case 'not_run':
    case 'unknown':
      return accepted
        ? {
            word: 'activity.approval.accepted',
            line: ['activity.approval.notRunAfterAccept'],
            tone: 'failed',
          }
        : NEVER_RAN;
    case 'declined':
      return { word: 'activity.approval.declined', line: [], tone: 'neutral' };
    case 'cancelled':
      return {
        word: 'activity.approval.cancelled',
        line: ['activity.approval.cancelledLine'],
        tone: 'neutral',
      };
    default:
      return NEVER_RAN;
  }
}

export function rowTone(row: ActivityRow): RowTone {
  if (row.kind === 'approval') return approvalWords(row).tone;
  if (row.status === 'completed') return 'ok';
  if (row.status === 'failed' || row.status === 'unknown_recovery') return 'failed';
  return 'neutral';
}

/** A run is named for its task; an approval for its outcome, then what it was about. */
export function rowTitle(row: ActivityRow, t: TFunction): string {
  if (row.kind === 'approval') {
    const what = row.brief !== undefined && row.brief !== '' ? row.brief : (row.toolName ?? '');
    const word = t(approvalWords(row).word);
    return what === '' ? word : `${word}: ${what}`;
  }
  return taskName({ Kind: row.taskKind ?? '', Payload: row.taskPayload }, t);
}

/** What happened: the summary of a finished run, the error and the retries of a failed one. */
export function rowLine(row: ActivityRow, t: TFunction): string {
  if (row.kind === 'approval') {
    return approvalWords(row)
      .line.map((key) => t(key))
      .join(' · ');
  }
  if (row.status === 'running') return t('activity.running');
  if (row.status === 'unknown_recovery') return t('activity.interrupted');
  if (row.status !== 'failed') return row.summary ?? '';
  const attempts = row.attempts ?? 1;
  return [row.lastError ?? '', attempts > 1 ? t('activity.retries', { count: attempts }) : '']
    .filter((part) => part !== '')
    .join(' · ');
}
