import { getJSON, sendJSON } from '../../api/json';

const PROPOSALS_PATH = '/api/proposals';
export const PROPOSALS_KEY = 'proposals';
// A leave that is never answered must not hold the other buttons for ever.
const LEAVE_MS = 10_000;

/** One thing Aura would start: `message` is the sentence a tap sends (internal/agui/proposals_api.go). */
export interface Proposal {
  readonly id: string;
  readonly icon: string;
  readonly title: string;
  readonly reason: string;
  readonly button: string;
  readonly message: string;
}

/** The server counts every call as an opening of the page. */
export async function fetchProposals(): Promise<readonly Proposal[]> {
  const wire = await getJSON<{ items?: readonly Proposal[] }>(PROPOSALS_PATH);
  return wire.items ?? [];
}

/** Takes one off the page, started or set aside. 404: it was already gone. */
export function leaveProposal(id: string): Promise<void> {
  return sendJSON(
    'POST',
    `${PROPOSALS_PATH}/${encodeURIComponent(id)}/leave`,
    undefined,
    AbortSignal.timeout(LEAVE_MS),
  );
}
