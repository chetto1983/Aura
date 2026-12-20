import type { TFunction } from 'i18next';
import type { ApprovalGrant } from '../approvals/useApprovalGrants';
import { taskName } from '../governance/taskName';
import type { ActivityRow } from './activityApi';

export type RowTone = 'ok' | 'failed' | 'attention' | 'neutral';

export const TONE_LED: Readonly<Record<RowTone, string>> = {
  ok: 'bg-success',
  failed: 'bg-danger',
  attention: 'bg-warning',
  neutral: 'bg-text-muted',
};

/** The hour and minute of an instant in the person's zone. */
export function timeOf(at: string, timeZone: string, language: string): string {
  return new Intl.DateTimeFormat(language, {
    hour: '2-digit',
    minute: '2-digit',
    timeZone,
  }).format(new Date(at));
}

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
// a new message closes a pending card as not_run too, and that one was never approved. A status
// this table does not know reads as never run: the panel never claims an approval it cannot vouch for.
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

function present(text: string | undefined): text is string {
  return text !== undefined && text !== '';
}

/**
 * A run is named for its task. An approval is named in its tool's own words: the title its server
 * declares, else the tool's name, then whom it sent to.
 */
export function rowTitle(row: ActivityRow, t: TFunction): string {
  if (row.kind === 'approval') {
    const what = present(row.title) ? row.title : (row.toolName ?? '');
    return present(row.recipients)
      ? [what, t('activity.approval.to', { who: row.recipients })].join(' · ')
      : what;
  }
  return taskName({ Kind: row.taskKind ?? '', Payload: row.taskPayload }, t);
}

/**
 * What happened: an approval's outcome then its scope or status; the summary of a finished run;
 * the error and the retries of a failed one.
 */
export function rowLine(row: ActivityRow, t: TFunction): string {
  if (row.kind === 'approval') {
    const words = approvalWords(row);
    return [words.word, ...words.line].map((key) => t(key)).join(' · ');
  }
  if (row.status === 'running') return t('activity.running');
  if (row.status === 'unknown_recovery') return t('activity.interrupted');
  if (row.status !== 'failed') return row.summary ?? '';
  const attempts = row.attempts ?? 1;
  return [row.lastError ?? '', attempts > 1 ? t('activity.retries', { count: attempts }) : '']
    .filter((part) => part !== '')
    .join(' · ');
}

/** A standing grant is named by the title of the card that created it, else by its tool. */
export function grantTitle(grant: ApprovalGrant): string {
  return present(grant.title) ? grant.title : grant.tool;
}

/**
 * A grant's line: what it covers past the tool, when that says more than its name, then that it
 * is always allowed and since when.
 */
export function grantLine(grant: ApprovalGrant, since: string, t: TFunction): string {
  const covers = [grant.action, grant.subject].filter(
    (part, i, parts) => part !== '' && part !== grant.tool && parts.indexOf(part) === i,
  );
  return [...covers, t('activity.grantAlways'), t('activity.grantSince', { date: since })].join(
    ' · ',
  );
}
