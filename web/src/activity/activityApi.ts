import { getJSON } from '../api/json';
import type { SentEdit } from '../approvals/sentEdits';
import type { SchedulerTask } from '../governance/governanceApi';

export const ACTIVITY_PATH = '/api/activity';
/** The panel's React Query key: a decided card invalidates it so the panel refreshes at once. */
export const ACTIVITY_KEY = 'activity';

/**
 * One thing that happened: a run Aura made on its own, an approval card the person decided, a
 * mail that was alerted, or the outage that stops the alerts. `id` is the run's, the card's or the
 * alert's own id. Empty fields are absent on the wire.
 */
export interface ActivityRow {
  readonly at: string;
  readonly kind: 'run' | 'approval' | 'mail_alert' | 'mail_alert_down';
  readonly id: string;
  readonly taskKind?: string;
  readonly taskPayload?: unknown;
  readonly status?: string;
  readonly summary?: string;
  readonly lastError?: string;
  readonly attempts?: number;
  readonly conversationId?: string;
  /** An approval's scope, set only on an accepted card: `once`, `session` or `always`. */
  readonly scope?: string;
  /** An approval's masked arguments, written for the model: shown on expand when details is absent. */
  readonly brief?: string;
  /** The arguments the card showed, one `key: value` per line, writeOnly values masked. */
  readonly details?: string;
  /** What the card's length limit cut from details: characters and whole arguments. */
  readonly omittedChars?: number;
  readonly omittedArgs?: number;
  /** What the person changed in the message before accepting it; details has the texts sent. */
  readonly edits?: readonly SentEdit[];
  /** An accepted call whose tool then returned an error. */
  readonly failed?: boolean;
  readonly toolName?: string;
  /** The title the tool's server declares, recorded when the card was parked. */
  readonly title?: string;
  /** Whom the card sent to, joined with ", "; a writeOnly field shows as ••••. */
  readonly recipients?: string;
  /** An alerted mail's sender and subject; absent when the ledger never read the mail's text. */
  readonly from?: string;
  readonly subject?: string;
  /** An alerted mail the person marked not useful. */
  readonly notUseful?: boolean;
  /** An outage's cause: `mail`, `model` or `context`; absent when the row does not say. */
  readonly cause?: string;
}

/** A day's runs and its decided approvals, each newest first and capped apart. */
export interface ActivityDay {
  readonly date: string;
  readonly rows: readonly ActivityRow[];
  readonly omitted: number;
  readonly approvals: readonly ActivityRow[];
  readonly approvalsOmitted: number;
}

export interface ActivitySnapshot {
  readonly timeZone: string;
  readonly upcoming: readonly SchedulerTask[];
  /** Today, then yesterday. */
  readonly days: readonly ActivityDay[];
}

// The panel is the desktop base, so a payload without a list must show an empty panel, not blank
// the cockpit.
export async function fetchActivity(): Promise<ActivitySnapshot> {
  const wire = await getJSON<Partial<ActivitySnapshot>>(ACTIVITY_PATH);
  return { timeZone: wire.timeZone ?? 'UTC', upcoming: wire.upcoming ?? [], days: wire.days ?? [] };
}
