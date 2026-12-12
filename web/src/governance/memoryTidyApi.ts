import { HttpError, getJSON, sendJSON } from '../api/json';

// memoryTidyApi.ts is the weekly memory tidy's switch (internal/agui/memory_tidy_api.go). The tidy
// is the signed-in person's own, so no call names anyone.

const ROUTE = '/api/memory-tidy';

export interface MemoryTidyStatus {
  readonly enabled: boolean;
  /** Null while it is off. */
  readonly next_run_at: string | null;
  readonly tz?: string;
  readonly last_run_failed: boolean;
}

/** Null on a deployment with no memory to tidy. */
export async function fetchMemoryTidy(): Promise<MemoryTidyStatus | null> {
  try {
    return await getJSON<MemoryTidyStatus>(ROUTE);
  } catch (error) {
    if (error instanceof HttpError && error.status === 503) return null;
    throw error;
  }
}

export function setMemoryTidy(enabled: boolean): Promise<MemoryTidyStatus> {
  return sendJSON<MemoryTidyStatus>('PUT', ROUTE, { enabled });
}
