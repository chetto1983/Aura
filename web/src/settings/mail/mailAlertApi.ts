import { HttpError, getJSON, sendJSON } from '../../api/json';

// mailAlertApi.ts is the person's important-mail alerts (internal/agui/mail_alert_api.go). They are
// the signed-in person's own, so no call names anyone.

const ROUTE = '/api/mail-alert';

/** What the cockpit shows: the switch, "Avvisami per…" and the two arms. */
export interface MailAlertStatus {
  readonly enabled: boolean;
  readonly sentence: string;
  readonly memory: boolean;
  readonly documents: boolean;
}

/** What a save sets, every key given or none: an absent key is left as it was. */
export type MailAlertChange = Partial<MailAlertStatus>;

/** The most characters "Avvisami per…" keeps, counted as the server counts them. */
export const SENTENCE_MAX = 300;

/** Null on a deployment with no database to keep the alerts in. */
export async function fetchMailAlert(): Promise<MailAlertStatus | null> {
  try {
    return await getJSON<MailAlertStatus>(ROUTE);
  } catch (error) {
    if (error instanceof HttpError && error.status === 503) return null;
    throw error;
  }
}

/** The server answers with the whole status after the change. */
export function setMailAlert(change: MailAlertChange): Promise<MailAlertStatus> {
  return sendJSON<MailAlertStatus>('PUT', ROUTE, change);
}
