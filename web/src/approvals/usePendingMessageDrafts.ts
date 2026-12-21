import { useQuery, type UseQueryResult } from '@tanstack/react-query';
import { APPROVALS_REFETCH_INTERVAL_MS } from './useApprovals';
import {
  fetchMessageDrafts,
  PENDING_DRAFTS_KEY,
  type MessageDraft,
} from './useThreadMessageDrafts';

// The caller's message drafts waiting for review in every conversation, polled at the approvals'
// cadence.

export function usePendingMessageDrafts(): UseQueryResult<readonly MessageDraft[]> {
  return useQuery({
    queryKey: PENDING_DRAFTS_KEY,
    queryFn: () => fetchMessageDrafts('/api/message-drafts/pending'),
    refetchInterval: APPROVALS_REFETCH_INTERVAL_MS,
    retry: false,
  });
}
