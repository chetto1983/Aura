import { getJSON, postJSON } from '../api/json';
import type { SentEdit } from '../approvals/sentEdits';
import type { SchedulerTask } from '../governance/schedulerApi';

export const ACTIVITY_PATH = '/api/activity';
/** The panel's React Query key: a decided card invalidates it so the panel refreshes at once. */
export const ACTIVITY_KEY = 'activity';

/**
 * One thing that happened: a run Aura made on its own, an approval card the person decided, or a
 * background job. `id` is the run's or the card's own id, or the job's key. Empty fields are absent
 * on the wire.
 */
export interface ActivityRow {
  readonly at: string;
  readonly kind: 'run' | 'approval' | 'job';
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
  /** The target the card named, then its arguments, one `key: value` per line, writeOnly ones masked. */
  readonly details?: string;
  /** What the card's length limit cut from details: characters and whole arguments. */
  readonly omittedChars?: number;
  readonly omittedArgs?: number;
  /** The files its card showed, by the name and the size they had. */
  readonly files?: readonly { readonly name: string; readonly size: number }[];
  /** What the person changed in the message before accepting it; details has the texts sent. */
  readonly edits?: readonly SentEdit[];
  /** An accepted call whose tool then returned an error. */
  readonly failed?: boolean;
  readonly toolName?: string;
  /** The title the tool's server declares, recorded when the card was parked; or a job's. */
  readonly title?: string;
  /** Whom the card sent to, joined with ", "; a writeOnly field shows as ••••. */
  readonly recipients?: string;
  /** A job's workers, for reading their steps and stopping them. */
  readonly children?: readonly string[];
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

/** Stops a background job whole, whatever its workers are doing. */
export async function stopJob(conversationId: string, job: string): Promise<void> {
  await postJSON(
    `/api/conversations/${encodeURIComponent(conversationId)}/jobs/${encodeURIComponent(job)}/stop`,
    undefined,
  );
}
