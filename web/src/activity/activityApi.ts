import { getJSON } from '../api/json';
import type { SchedulerTask } from '../governance/governanceApi';

export const ACTIVITY_PATH = '/api/activity';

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
  readonly brief?: string;
  readonly toolName?: string;
}

export interface ActivityDay {
  readonly date: string;
  readonly rows: readonly ActivityRow[];
  readonly omitted: number;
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
