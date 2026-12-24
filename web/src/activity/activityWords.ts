import type { TFunction } from 'i18next';
import { approvalQuestion } from '../approvals/approvalQuestion';
import type { ApprovalGrant } from '../approvals/useApprovalGrants';
import type { Approval } from '../approvals/useApprovals';
import { taskName } from '../governance/taskName';
import type { ActivityRow } from './activityApi';
import type { MailFollow } from './followsApi';

export type RowTone = 'ok' | 'failed' | 'attention' | 'neutral';

export const TONE_LED: Readonly<Record<RowTone, string>> = {
  ok: 'bg-success',
  failed: 'bg-danger',
  attention: 'bg-warning',
  neutral: 'bg-text-muted',
};

/**
 * The hour and minute of an instant in the person's zone, and its day and month too when that
 * zone puts it on another day than `day` (YYYY-MM-DD).
 */
export function timeOf(
  at: string,
  timeZone: string | undefined,
  language: string | undefined,
  day?: string,
): string {
  const instant = new Date(at);
  const onDay =
    day === undefined ||
    new Intl.DateTimeFormat('en-CA', {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      timeZone,
    }).format(instant) === day;
  return new Intl.DateTimeFormat(language, {
    ...(onDay ? {} : { day: 'numeric', month: 'short' }),
    hour: '2-digit',
    minute: '2-digit',
    timeZone,
  }).format(instant);
}

/** An instant's day in the person's zone, "ven 26 dic" or "Fri 26 Dec". */
export function dayOf(at: string, timeZone: string, language: string): string {
  const parts = new Intl.DateTimeFormat(language, {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
    timeZone,
  }).formatToParts(new Date(at));
  return (['weekday', 'day', 'month'] as const)
    .map((type) => parts.find((part) => part.type === type)?.value ?? '')
    .join(' ');
}

/** The zone and language a row's own time is said in, and the day (YYYY-MM-DD) it is shown under. */
export interface RowClock {
  readonly timeZone: string;
  readonly language: string;
  readonly date: string;
}

const DOWN_KEY: Readonly<Record<string, string>> = {
  mail: 'activity.mailAlert.down.mail',
  model: 'activity.mailAlert.down.model',
  context: 'activity.mailAlert.down.context',
};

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

/** Whether an approved call is a message: only its card names whom it sends to. */
const sends = (row: ActivityRow) => present(row.recipients);

// Only an accept records a scope, so a scope tells an accepted card from one closed unanswered:
// a new message closes a pending card as not_run too, and that one was never approved. A status
// this table does not know reads as never run: the panel never claims an approval it cannot vouch for.
function approvalWords(row: ActivityRow): ApprovalWords {
  const accepted = (row.scope ?? '') !== '';
  const scope = SCOPE_KEY[row.scope ?? ''];
  const scopeLine = scope === undefined ? [] : [scope];
  switch (row.status) {
    case 'accepted':
      return {
        word: 'activity.approval.accepted',
        line: [sends(row) ? 'activity.approval.notSentYet' : 'activity.approval.notRunYet'],
        tone: 'neutral',
      };
    case 'done':
      return row.failed === true
        ? {
            word: 'activity.approval.accepted',
            line: [...scopeLine, 'activity.approval.failed'],
            tone: 'failed',
          }
        : { word: 'activity.approval.accepted', line: scopeLine, tone: 'ok' };
    case 'running':
      return {
        word: 'activity.approval.accepted',
        line: [...scopeLine, 'activity.approval.running'],
        tone: 'neutral',
      };
    case 'unknown':
      return {
        word: 'activity.approval.accepted',
        line: [...scopeLine, 'activity.approval.unknown'],
        tone: 'attention',
      };
    case 'not_run':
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

/** What came of a decided card. held: another card of its conversation still waits, and an approved
 *  message leaves after it. */
export function approvalLine(row: ActivityRow, t: TFunction, held: boolean): string {
  const { word, line } = approvalWords(row);
  const words =
    held && row.status === 'accepted' && sends(row) ? ['approval.message.held'] : [word, ...line];
  const edited = row.edits === undefined ? [] : ['approval.edit.edited'];
  return [...words, ...edited].map((key) => t(key)).join(' · ');
}

export function rowTone(row: ActivityRow): RowTone {
  if (row.kind === 'approval') return approvalWords(row).tone;
  if (row.kind === 'mail_alert') return 'attention';
  if (row.kind === 'mail_alert_down') return 'failed';
  if (row.status === 'completed') return 'ok';
  if (row.status === 'failed' || row.status === 'unknown_recovery') return 'failed';
  return 'neutral';
}

export function present(text: string | undefined): text is string {
  return text !== undefined && text !== '';
}

/**
 * An approval in its tool's own words, decided or pending: the title its server declares, else the
 * tool's name, then whom it sends to.
 */
export function approvalTitle(
  approval: { readonly title?: string; readonly toolName?: string; readonly recipients?: string },
  t: TFunction,
): string {
  const what = present(approval.title) ? approval.title : (approval.toolName ?? '');
  return present(approval.recipients)
    ? [what, t('activity.approval.to', { who: approval.recipients })].join(' · ')
    : what;
}

/** An approval that waits, by its title or, without one, by what it asks. */
export function waitingTitle(approval: Approval, t: TFunction): string {
  return present(approval.title) ? approvalTitle(approval, t) : approvalQuestion(approval, t);
}

/** A run is named for its task, an approval in its tool's own words (approvalTitle). */
export function rowTitle(row: ActivityRow, t: TFunction): string {
  if (row.kind === 'approval') return approvalTitle(row, t);
  if (row.kind === 'mail_alert' || row.kind === 'mail_alert_down') {
    return t('activity.mailAlert.title');
  }
  return taskName({ Kind: row.taskKind ?? '', Payload: row.taskPayload }, t);
}

/**
 * What happened: an approval's outcome then its scope or status, and that its text was corrected;
 * the summary of a finished run; the error and the retries of a failed one; an alerted mail's
 * sender and subject; an outage's cause and the hour it began, said in the clock's zone.
 */
export function rowLine(row: ActivityRow, t: TFunction, clock?: RowClock): string {
  if (row.kind === 'approval') return approvalLine(row, t, false);
  if (row.kind === 'mail_alert') {
    const mail = [row.from, row.subject].filter(present).join(' — ');
    return [mail, row.notUseful === true ? t('activity.mailAlert.notUseful') : '']
      .filter((part) => part !== '')
      .join(' · ');
  }
  if (row.kind === 'mail_alert_down') {
    const key = DOWN_KEY[row.cause ?? ''] ?? 'activity.mailAlert.down.generic';
    return t(key, { time: timeOf(row.at, clock?.timeZone, clock?.language, clock?.date) });
  }
  if (row.status === 'running') return t('activity.running');
  if (row.status === 'unknown_recovery') return t('activity.interrupted');
  if (row.status !== 'failed') return row.summary ?? '';
  const attempts = row.attempts ?? 1;
  return [row.lastError ?? '', attempts > 1 ? t('activity.retries', { count: attempts }) : '']
    .filter((part) => part !== '')
    .join(' · ');
}

export function followSubject(follow: MailFollow, t: TFunction): string {
  return follow.subject === '' ? t('activity.follow.noSubject') : follow.subject;
}

/** A standing grant is named by the title of the card that created it, else by its tool. */
export function grantTitle(grant: ApprovalGrant): string {
  return present(grant.title) ? grant.title : grant.tool;
}

function wordsOf(text: string): string[] {
  return text
    .toLowerCase()
    .split(/[^\p{L}\p{N}]+/u)
    .filter((word) => word !== '');
}

/** Whether part's words are whole words of text, one after the other, case aside. */
function isWordOf(text: string, part: string): boolean {
  const words = wordsOf(text);
  const run = wordsOf(part);
  return (
    run.length > 0 && words.some((_, start) => run.every((word, i) => words[start + i] === word))
  );
}

/** Whether text is nothing but the parts, joined by spaces or punctuation. */
function joinOf(text: string, parts: readonly string[]): boolean {
  const rest = parts.reduce((left, part) => (part === '' ? left : left.replace(part, '')), text);
  return /^[\s\p{P}]*$/u.test(rest);
}

/**
 * A grant's line: what it covers past its tool and its title, only when that says more than they
 * do, then that it is always allowed and since when. The subject is the tool and the action joined
 * on the server, so it shows only when it is something else.
 */
export function grantLine(grant: ApprovalGrant, since: string, t: TFunction): string {
  const named = [grant.tool, grantTitle(grant)];
  const covers = [
    grant.action !== '' && !named.some((name) => isWordOf(name, grant.action)) ? grant.action : '',
    joinOf(grant.subject, [grant.tool, grant.action]) ? '' : grant.subject,
  ].filter((part) => part !== '');
  return [...covers, t('activity.grantAlways'), t('activity.grantSince', { date: since })].join(
    ' · ',
  );
}

/**
 * A grant's name on its Revoca button: its title, and when another grant shares the title what
 * tells it apart, its subject past that title, else its action, else its tool.
 */
export function grantName(grant: ApprovalGrant, grants: readonly ApprovalGrant[]): string {
  const title = grantTitle(grant);
  const shared = grants.filter((other) => grantTitle(other) === title).length > 1;
  if (!shared) return title;
  const subject = grant.subject.startsWith(`${title} `)
    ? grant.subject.slice(title.length + 1)
    : grant.subject;
  const apart = [subject.trim(), grant.action, grant.tool].find(present);
  return apart === undefined ? title : `${title} · ${apart}`;
}
