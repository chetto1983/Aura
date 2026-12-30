import { getJSON, HttpError, postJSON } from '../api/json';

export const MAIL_FOLLOWS_PATH = '/api/mail-follows';
/** The follow-ups' React Query key: an answer invalidates it, so both lists refresh. */
export const MAIL_FOLLOWS_KEY = 'mail-follows';

export type FollowAnswer = 'drop' | 'later' | 'continue';

/** A mail conversation the person asked Aura to follow, kept 30 days once it is over. Times are RFC 3339 in UTC. */
export interface MailFollow {
  readonly id: number;
  readonly state: 'open' | 'answered' | 'expired' | 'undelivered' | 'dropped';
  readonly counterpart: string;
  readonly subject: string;
  readonly deadline: string;
  readonly changed_at: string;
  /** Where the person asked; null when nowhere, or when that conversation is gone. */
  readonly conversation_id: string | null;
  /** The day the mail was sent, and the one its deadline is told: YYYY-MM-DD in the person's zone. */
  readonly sent_on: string;
  readonly remind_on: string;
}

/** The follow-ups; none where the daemon keeps no follow-ups (503). */
export async function fetchMailFollows(): Promise<readonly MailFollow[]> {
  try {
    const wire = await getJSON<unknown>(MAIL_FOLLOWS_PATH);
    return Array.isArray(wire) ? (wire as MailFollow[]) : [];
  } catch (error) {
    if (error instanceof HttpError && error.status === 503) return [];
    throw error;
  }
}

export function postFollowAnswer(id: number, action: FollowAnswer): Promise<MailFollow> {
  return postJSON<MailFollow>(`${MAIL_FOLLOWS_PATH}/${String(id)}/answer`, { action });
}
