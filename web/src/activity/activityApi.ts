import { getJSON } from '../api/json';
import type { SchedulerTask } from '../governance/governanceApi';

export const ACTIVITY_PATH = '/api/activity';
/** The panel's React Query key: a decided card invalidates it so the panel refreshes at once. */
export const ACTIVITY_KEY = 'activity';

/**
 * One thing that happened: a run Aura made on its own, or an approval card the person decided.
 * `id` is the run's or the card's own id. Empty fields are absent on the wire.
 */
export interface ActivityRow {
  readonly at: string;
  readonly kind: 'run' | 'approval';
  readonly id: string;
  readonly taskId?: string;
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
  /** An accepted call whose tool then returned an error. */
  readonly failed?: boolean;
  readonly toolName?: string;
  /** The title the tool's server declares, recorded when the card was parked. */
  readonly title?: string;
  /** Whom the card sent to, joined with ", "; a writeOnly field shows as ••••. */
  readonly recipients?: string;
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

export function fetchActivity(): Promise<ActivitySnapshot> {
  return getJSON<ActivitySnapshot>(ACTIVITY_PATH);
}
