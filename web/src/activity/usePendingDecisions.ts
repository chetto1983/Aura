import { useMemo } from 'react';
import { useApprovals, type Approval } from '../approvals/useApprovals';
import { usePendingMessageDrafts } from '../approvals/usePendingMessageDrafts';
import type { MessageDraft } from '../approvals/useThreadMessageDrafts';

// What waits for the person across conversations: the pending approvals and questions, then the
// message drafts. Neither read carries a time the other shares, so each keeps the server's order.

export type PendingDecision =
  | { readonly kind: 'approval'; readonly approval: Approval }
  | { readonly kind: 'draft'; readonly draft: MessageDraft };

export function usePendingDecisions(): {
  readonly items: readonly PendingDecision[];
  readonly count: number;
  readonly isError: boolean;
} {
  const approvals = useApprovals();
  const drafts = usePendingMessageDrafts();
  const items = useMemo<readonly PendingDecision[]>(
    () => [
      ...(approvals.data ?? []).map((approval) => ({ kind: 'approval' as const, approval })),
      // A draft that expired since the server read it would open no card.
      ...(drafts.data ?? [])
        .filter((draft) => draft.status === 'pending')
        .map((draft) => ({ kind: 'draft' as const, draft })),
    ],
    [approvals.data, drafts.data],
  );
  return { items, count: items.length, isError: approvals.isError || drafts.isError };
}
