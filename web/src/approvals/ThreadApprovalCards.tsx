import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ElicitationCard } from '../questions/ElicitationCard';
import { isPendingQuestion, type ElicitationItem } from '../questions/useThreadElicitations';
import { InlineApprovalCard } from './InlineApprovalCard';
import { MessageDraftCard } from './MessageDraftCard';
import { ScrolledIntoView } from './ScrolledIntoView';
import type { Approval } from './useApprovals';
import type { ApprovalResolution, ApprovalResolutionAttempt } from './useThreadApprovals';
import type { ThreadMessageDrafts } from './useThreadMessageDrafts';

interface Announcement {
  readonly id: number;
  readonly text: string;
}

export interface ThreadApprovalCardsProps {
  /** Already-filtered active-thread rows in deterministic backend order. */
  readonly approvals: readonly Approval[];
  readonly messageDrafts?: ThreadMessageDrafts;
  /** A mounted MCP server's forms for this thread, in arrival order. useThreadElicitations
   *  drops an unanswered form with its run and a receipt with the next run, so each one here
   *  is still worth showing. */
  readonly elicitations?: readonly ElicitationItem[];
  readonly isStreaming?: boolean;
  readonly onResolutionStarted?: (attempt: ApprovalResolutionAttempt) => void;
  readonly onResolutionFailed?: (attempt: ApprovalResolutionAttempt) => void | Promise<void>;
  readonly onResolved?: (resolution: ApprovalResolution) => void | Promise<void>;
}

export function ThreadApprovalCards({
  approvals,
  messageDrafts,
  elicitations = [],
  isStreaming,
  onResolutionStarted,
  onResolutionFailed,
  onResolved,
}: ThreadApprovalCardsProps) {
  const { t } = useTranslation();
  const [announcement, setAnnouncement] = useState<Announcement>({ id: 0, text: '' });
  const lead = [
    ...(messageDrafts?.drafts ?? []).filter((draft) => draft.status === 'pending').map((d) => d.id),
    ...approvals.filter((approval) => approval.terminal !== true).map((a) => a.token),
    ...elicitations.filter(isPendingQuestion).map((item) => item.question.id),
  ][0];
  const streaming = isStreaming !== undefined ? { isStreaming } : {};

  function handleResolved(resolution: ApprovalResolution) {
    const key =
      resolution.action === 'accept'
        ? 'approval.card.answered'
        : resolution.action === 'decline'
          ? 'approval.card.declined'
          : 'approval.card.cancelled';
    setAnnouncement((current) => ({ id: current.id + 1, text: t(key) }));
    void onResolved?.(resolution);
  }

  // The cards are the last thing in the thread's own scroller, at full height: a card taller
  // than the screen (a plugin install on a phone, operator report 2026-10-28; a long mail
  // draft, 2026-12-21) is read and reached by scrolling the thread, never clipped by the
  // composer. Empty, the region is `contents` so the thread's space-y adds no gap for it.
  return (
    <div
      data-testid="thread-approvals"
      className={
        approvals.length + elicitations.length + (messageDrafts?.drafts.length ?? 0) > 0
          ? 'flex flex-col gap-2'
          : 'contents'
      }
    >
      {messageDrafts?.drafts.map((draft) => (
        <ScrolledIntoView key={draft.id} lead={draft.id === lead}>
          <MessageDraftCard
            draft={draft}
            busy={messageDrafts.isResolving}
            onResolve={messageDrafts.resolve}
          />
        </ScrolledIntoView>
      ))}
      {approvals.map((approval) => (
        <ScrolledIntoView
          key={approval.token}
          lead={approval.token === lead && approval.terminal !== true}
        >
          <InlineApprovalCard
            approval={approval}
            {...streaming}
            {...(onResolutionStarted !== undefined ? { onResolutionStarted } : {})}
            {...(onResolutionFailed !== undefined ? { onResolutionFailed } : {})}
            onResolved={handleResolved}
          />
        </ScrolledIntoView>
      ))}
      {elicitations.map((item) => (
        <ScrolledIntoView
          key={item.question.id}
          lead={item.question.id === lead && isPendingQuestion(item)}
        >
          <ElicitationCard item={item} {...streaming} />
        </ScrolledIntoView>
      ))}
      <p
        key={announcement.id}
        role="status"
        aria-live="polite"
        aria-atomic="true"
        className="sr-only"
      >
        {announcement.text}
      </p>
    </div>
  );
}
