import { getJSON, httpErrorFrom } from '../../api/json';

const PROPOSALS_PATH = '/api/proposals';
export const PROPOSALS_KEY = 'proposals';
// A leave that is never answered must not hold the other buttons for ever.
const LEAVE_MS = 10_000;

/** One thing Aura would start (internal/agui/proposals_api.go). */
export interface Proposal {
  readonly id: string;
  readonly icon: string;
  readonly title: string;
  readonly reason: string;
  readonly button: string;
}

/** The server counts every call as an opening of the page. */
export async function fetchProposals(): Promise<readonly Proposal[]> {
  const wire = await getJSON<{ items?: readonly Proposal[] }>(PROPOSALS_PATH);
  return wire.items ?? [];
}

/** Takes one off the page, started or set aside. 404: it was already gone. The same key again
 * repeats the first answer. */
export async function leaveProposal(id: string, idempotencyKey: string): Promise<void> {
  const res = await fetch(`${PROPOSALS_PATH}/${encodeURIComponent(id)}/leave`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'Idempotency-Key': idempotencyKey },
    credentials: 'same-origin',
    signal: AbortSignal.timeout(LEAVE_MS),
  });
  if (!res.ok) throw await httpErrorFrom(res);
}
