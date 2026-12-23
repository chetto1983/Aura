import { getJSON, HttpError, postJSON } from '../api/json';

export const MAIL_FOLLOWS_PATH = '/api/mail-follows';
/** The follow-ups' React Query key: an answer invalidates it, so both lists refresh. */
export const MAIL_FOLLOWS_KEY = 'mail-follows';

export type FollowAnswer = 'drop' | 'later' | 'continue';

/** A mail conversation the person asked Aura to follow. Times are RFC 3339 in UTC. */
export interface MailFollow {
  readonly id: number;
  readonly state: 'open' | 'answered' | 'expired' | 'undelivered';
  readonly counterpart: string;
  readonly subject: string;
  readonly deadline: string;
  readonly changed_at: string;
  /** Where the person asked; null when nowhere, or when that conversation is gone. */
  readonly conversation_id: string | null;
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

/**
 * The message "Prepara il sollecito" leaves in the composer, the one Telegram's button sends
 * (prepareReminderText). Aura reads it, so it is Italian whatever the cockpit's language.
 */
export function reminderSentence(id: number): string {
  return `Prepara il sollecito per la conversazione seguita n. ${String(id)}.`;
}
