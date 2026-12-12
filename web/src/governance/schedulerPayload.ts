/**
 * payloadText unwraps the shape the scheduler stores: the sentence the operator dictated.
 *
 * It lives in its own module because BOTH the board row and the edit dialog need it — the row
 * to say what will fire, the dialog to open on those words instead of an empty box that
 * silently keeps them. Reported 2026-09-07: the API stripped the payload as "private prompt
 * material", so a reminder was unreadable until it arrived on Telegram and changing it meant
 * retyping it blind.
 *
 * It reads {text} for a reminder and {goal} for an agent_job, and answers '' for anything else:
 * a field prefilled with a JSON blob, or a row showing one, is worse than nothing.
 */
export function payloadText(payload: unknown): string {
  if (payload === null || typeof payload !== 'object') return '';
  const record = payload as Record<string, unknown>;
  for (const key of ['text', 'goal']) {
    const value = record[key];
    if (typeof value === 'string') return value;
  }
  return '';
}

const TEXT_KEY: Readonly<Partial<Record<string, string>>> = { reminder: 'text', agent_job: 'goal' };

/** Whether the operator may rename the task and reword what it does. */
export function payloadIsEditable(kind: string): boolean {
  return TEXT_KEY[kind] !== undefined;
}

/** The name on the board: payload.title, which the task tool asks for. '' when there is none. */
export function payloadTitle(payload: unknown): string {
  if (payload === null || typeof payload !== 'object') return '';
  const title = (payload as Record<string, unknown>).title;
  return typeof title === 'string' ? title.trim() : '';
}

/**
 * editedPayload is the stored payload with the two fields the dialog owns replaced. Every other
 * key stays: the dialog used to send {goal} alone, and changing the hour of a job dropped its
 * keep_results. A blank text keeps the stored one, because a task cannot fire without it.
 */
export function editedPayload(
  kind: string,
  stored: unknown,
  title: string,
  text: string,
): Record<string, unknown> | undefined {
  const textKey = TEXT_KEY[kind];
  if (textKey === undefined) return undefined;
  const next: Record<string, unknown> = { ...(stored as Record<string, unknown> | undefined) };
  delete next.title;
  if (text.trim() !== '') next[textKey] = text.trim();
  if (title.trim() !== '') next.title = title.trim();
  return next;
}
