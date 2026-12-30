import { errorDetail } from '../http';
import type { QueuedWorkerTarget } from '../runControlTarget';

/** The queue row a still queued worker is stopped by; none once it has started or ended. */
export async function queuedWorkerTarget(
  conversationId: string,
  childId: string,
): Promise<QueuedWorkerTarget | undefined> {
  const res = await fetch(
    `/api/conversations/${encodeURIComponent(conversationId)}/swarm/${encodeURIComponent(childId)}/controls`,
    { credentials: 'same-origin' },
  );
  if (!res.ok) throw new Error(await errorDetail(res));
  const data: unknown = await res.json();
  const queued =
    typeof data === 'object' && data !== null && 'queued_target' in data
      ? data.queued_target
      : undefined;
  if (queued === undefined) return undefined;
  if (
    typeof queued !== 'object' ||
    queued === null ||
    !('job_id' in queued) ||
    typeof queued.job_id !== 'string' ||
    queued.job_id === '' ||
    !('attempt_count' in queued) ||
    typeof queued.attempt_count !== 'number' ||
    !Number.isInteger(queued.attempt_count) ||
    queued.attempt_count < 0 ||
    queued.attempt_count > 2147483647
  )
    throw new Error('Invalid worker queued target');
  return queued as QueuedWorkerTarget;
}
