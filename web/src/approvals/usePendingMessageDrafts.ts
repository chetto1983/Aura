import { useQuery, type UseQueryResult } from '@tanstack/react-query';
import { APPROVALS_REFETCH_INTERVAL_MS } from './useApprovals';
import {
  fetchMessageDrafts,
  PENDING_DRAFTS_KEY,
  type MessageDraft,
} from './useThreadMessageDrafts';

// The caller's message drafts waiting for review in every conversation, polled at the approvals'
// cadence.

export const pendingDraftsRead = {
  queryKey: PENDING_DRAFTS_KEY,
  queryFn: () => fetchMessageDrafts('/api/message-drafts/pending'),
  retry: false,
};

export function usePendingMessageDrafts(): UseQueryResult<readonly MessageDraft[]> {
  return useQuery({
    ...pendingDraftsRead,
    refetchInterval: APPROVALS_REFETCH_INTERVAL_MS,
  });
}
