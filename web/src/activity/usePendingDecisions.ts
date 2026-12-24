import { useMemo } from 'react';
import { isWaitingCall } from '../approvals/approvalState';
import { useApprovals, type Approval } from '../approvals/useApprovals';
import { usePendingMessageDrafts } from '../approvals/usePendingMessageDrafts';
import type { MessageDraft } from '../approvals/useThreadMessageDrafts';
import type { MailFollow } from './followsApi';
import { useMailFollows } from './useFollows';

// What waits for the person across conversations: the pending approvals and questions, then the
// message drafts, then the expired mail follow-ups. No two reads carry a time they share, so the
// first two keep the server's order and the follow-ups come newest first.

export type PendingDecision =
  | { readonly kind: 'approval'; readonly approval: Approval }
  | { readonly kind: 'draft'; readonly draft: MessageDraft }
  | { readonly kind: 'follow'; readonly follow: MailFollow };

/** One that holds the turn of its conversation. */
export type CardDecision = Exclude<PendingDecision, { kind: 'follow' }>;

export function conversationOf(item: CardDecision): string {
  return item.kind === 'approval' ? item.approval.conversation_id : item.draft.conversation_id;
}

export function usePendingDecisions(): {
  readonly items: readonly PendingDecision[];
  /** The tool calls among them, which are answered in their row. */
  readonly waitingCalls: readonly Approval[];
  readonly count: number;
  readonly isError: boolean;
  /** When the follow-ups were last read. */
  readonly followsReadAt: number;
} {
  const approvals = useApprovals();
  const drafts = usePendingMessageDrafts();
  const follows = useMailFollows();
  const items = useMemo<readonly PendingDecision[]>(
    () => [
      ...(approvals.data ?? []).map((approval) => ({ kind: 'approval' as const, approval })),
      // A draft that expired since the server read it would open no card.
      ...(drafts.data ?? [])
        .filter((draft) => draft.status === 'pending')
        .map((draft) => ({ kind: 'draft' as const, draft })),
      ...(follows.data ?? [])
        .filter((follow) => follow.state === 'expired')
        .sort((a, b) => b.changed_at.localeCompare(a.changed_at))
        .map((follow) => ({ kind: 'follow' as const, follow })),
    ],
    [approvals.data, drafts.data, follows.data],
  );
  const waitingCalls = useMemo(
    () => (approvals.data ?? []).filter(isWaitingCall),
    [approvals.data],
  );
  return {
    items,
    waitingCalls,
    count: items.length,
    isError: approvals.isError || drafts.isError || follows.isError,
    followsReadAt: follows.dataUpdatedAt,
  };
}
