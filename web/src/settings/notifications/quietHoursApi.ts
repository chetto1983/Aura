import { HttpError, getJSON, sendJSON } from '../../api/json';

// quietHoursApi.ts is the person's «Non disturbare» (internal/agui/quiet_hours_api.go). The window
// is the signed-in person's own, so no call names anyone.

const ROUTE = '/api/quiet-hours';

/** Two "HH:MM" times; both absent while quiet hours are off. */
export interface QuietHoursWindow {
  readonly start?: string;
  readonly end?: string;
}

/** Null on a deployment with no database to keep the window in. */
export async function fetchQuietHours(): Promise<QuietHoursWindow | null> {
  try {
    return await getJSON<QuietHoursWindow>(ROUTE);
  } catch (error) {
    if (error instanceof HttpError && error.status === 503) return null;
    throw error;
  }
}

/** An empty window turns quiet hours off. */
export function setQuietHours(window: QuietHoursWindow): Promise<QuietHoursWindow> {
  return sendJSON<QuietHoursWindow>('PUT', ROUTE, window);
}
