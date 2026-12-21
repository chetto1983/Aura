import { useContext, useEffect, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ThreadScrollContext } from '../chat/ThreadScrollContext';
import { ElicitationCard } from '../questions/ElicitationCard';
import type { ElicitationItem } from '../questions/useThreadElicitations';
import { InlineApprovalCard } from './InlineApprovalCard';
import { MessageDraftCard } from './MessageDraftCard';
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

// Scrolls the thread, and nothing above it, the least that shows the card; a card taller than
// the thread shows its top, where reading starts.
function scrollNearest(viewport: HTMLElement, card: HTMLElement) {
  const view = viewport.getBoundingClientRect();
  const box = card.getBoundingClientRect();
  const above = box.top - view.top;
  const below = box.bottom - view.bottom;
  if (above < 0) viewport.scrollTop += above;
  else if (below > 0) viewport.scrollTop += Math.min(below, above);
}

// A card that arrives while the reader is up the thread, or while a reply streams, is brought
// on screen once. While the thread holds a search hit it stays put: the hit is what was asked for.
function ScrolledIntoView({ children }: { readonly children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  const thread = useContext(ThreadScrollContext);
  useEffect(() => {
    const viewport = thread?.viewportRef.current;
    if (thread?.holding !== false || !viewport || !ref.current) return;
    scrollNearest(viewport, ref.current);
    // Once per mounted card: a later change of the hold is not a new card.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return <div ref={ref}>{children}</div>;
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
        <ScrolledIntoView key={draft.id}>
          <MessageDraftCard
            draft={draft}
            busy={messageDrafts.isResolving}
            onResolve={messageDrafts.resolve}
          />
        </ScrolledIntoView>
      ))}
      {approvals.map((approval) => (
        <ScrolledIntoView key={approval.token}>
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
        <ScrolledIntoView key={item.question.id}>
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
