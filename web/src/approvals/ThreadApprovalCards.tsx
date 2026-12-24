import { useState, type ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { LEAD_CARD_ATTRIBUTE } from '../chat/useHeldCard';
import { ElicitationCard } from '../questions/ElicitationCard';
import type { ElicitationItem } from '../questions/useThreadElicitations';
import { ApprovalGroupCard } from './ApprovalGroupCard';
import { waits, type ThreadApprovalGroup } from './approvalGroup';
import { goneWords } from './approvalQuestion';
import { InlineApprovalCard } from './InlineApprovalCard';
import { groupLeadId } from './leadCard';
import { MessageDraftCard } from './MessageDraftCard';
import { isTerminal, outcomeWords } from './approvalState';
import { useLostEdit } from './messageEdits';
import { outcomeOf } from './useApprovalAnswer';
import type { Approval } from './useApprovals';
import type { ApprovalResolution, ApprovalResolutionAttempt } from './useThreadApprovals';
import type { StopRequest } from './approvalState';
import type { ThreadMessageDrafts } from './useThreadMessageDrafts';

interface Announcement {
  readonly id: number;
  readonly text: string;
  /** Shown too, where the card it is about was. */
  readonly onScreen?: boolean;
}

export interface ThreadApprovalCardsProps {
  /** Already-filtered active-thread rows in deterministic backend order. */
  readonly approvals: readonly Approval[];
  /** Those among them that wait to be approved, which share a card. */
  readonly approvalGroup: ThreadApprovalGroup;
  readonly messageDrafts?: ThreadMessageDrafts;
  /** A mounted MCP server's forms for this thread, in arrival order. useThreadElicitations
   *  drops an unanswered form with its run and a receipt with the next run, so each one here
   *  is still worth showing. */
  readonly elicitations?: readonly ElicitationItem[];
  /** The card the thread holds in view (leadCardId). */
  readonly leadCard?: string | undefined;
  readonly isStreaming?: boolean;
  /** Where the Stop of this thread is. */
  readonly stop?: StopRequest;
  readonly isStopping?: (conversationId: string) => boolean;
  readonly onResolutionStarted?: (attempt: ApprovalResolutionAttempt) => boolean | undefined;
  readonly onResolutionFailed?: (attempt: ApprovalResolutionAttempt) => void | Promise<void>;
  readonly onResolved?: (resolution: ApprovalResolution) => void | Promise<void>;
}

export function ThreadApprovalCards({
  approvals,
  approvalGroup,
  messageDrafts,
  elicitations = [],
  leadCard,
  isStreaming,
  stop = 'none',
  onResolutionStarted,
  onResolutionFailed,
  onResolved,
  isStopping,
}: ThreadApprovalCardsProps) {
  const { t } = useTranslation();
  const [announcement, setAnnouncement] = useState<Announcement>({ id: 0, text: '' });
  const marked = (id: string) => (id === leadCard ? { [LEAD_CARD_ATTRIBUTE]: '' } : {});
  const streaming = isStreaming !== undefined ? { isStreaming } : {};

  const { group, decided, cancelled, toggle } = approvalGroup;
  const [seen, setSeen] = useState({ group, isStreaming });
  const lost = useLostEdit(seen.group.lines.filter(waits).map(({ approval }) => approval.token));
  if (seen.group !== group || seen.isStreaming !== isStreaming) {
    setSeen({ group, isStreaming });
    const gone = seen.group.lines.find(({ approval }) => approval.token === lost)?.approval;
    if (gone !== undefined && group.lines.length === 0) {
      // Nothing else would tell the person that the text they were changing may have left as it was.
      const text = goneWords(gone, t);
      setAnnouncement((last) => ({ id: last.id + 1, text, onScreen: true }));
    } else if (group.lines.length > 0 || isStreaming === true) {
      setAnnouncement(({ id, text }) => ({ id, text }));
    }
  }

  const [stopSeen, setStopSeen] = useState(stop);
  if (stopSeen !== stop) {
    setStopSeen(stop);
    // What was said of an answer before the Stop is not true any more, or not known to be.
    if (stop === 'asking') setAnnouncement(({ id }) => ({ id, text: '' }));
    // Not while a line cannot say whether it was carried out: this would answer for it.
    const known = !group.lines.some(({ state }) => state === 'unsettled');
    if (stop === 'stopped' && stopSeen === 'asking' && known) {
      const text = t('approval.card.cancelled');
      setAnnouncement((last) => ({ id: last.id + 1, text }));
    }
  }

  function handleResolved(resolution: ApprovalResolution) {
    if (resolution.stopping !== true || resolution.action !== 'accept') {
      const words = outcomeWords(resolution.approval, outcomeOf(resolution));
      setAnnouncement((last) => ({ id: last.id + 1, text: t(words) }));
    }
    void onResolved?.(resolution);
  }

  const lifecycle = {
    ...streaming,
    ...(onResolutionStarted !== undefined ? { onResolutionStarted } : {}),
    ...(onResolutionFailed !== undefined ? { onResolutionFailed } : {}),
    ...(isStopping !== undefined ? { isStopping } : {}),
    onResolved: handleResolved,
  };
  const requests: ReactElement[] = [];
  const groupCard = (
    <ApprovalGroupCard
      key={`group:${String(group.id)}`}
      {...lifecycle}
      group={group}
      onDecided={decided}
      onCancelled={cancelled}
      onToggle={toggle}
      lead={leadCard === groupLeadId(group)}
    />
  );
  for (const approval of approvals) {
    if (group.lines.some((line) => line.approval.token === approval.token)) {
      if (!requests.includes(groupCard)) requests.push(groupCard);
    } else if (approval.kind !== 'approval' || isTerminal(approval)) {
      requests.push(
        <div key={approval.token} {...marked(approval.token)}>
          <InlineApprovalCard approval={approval} {...lifecycle} />
        </div>,
      );
    }
  }

  // The cards are the last thing in the thread's own scroller, at full height: a card taller
  // than the screen (a plugin install on a phone, operator report 2026-10-28; a long mail
  // draft, 2026-12-21) is read and reached by scrolling the thread, never clipped by the
  // composer. Empty, the region is `contents`: without a box, the top margin the thread gives
  // every child after the first takes no room.
  return (
    <div
      data-testid="thread-approvals"
      className={
        announcement.onScreen === true ||
        requests.length + elicitations.length + (messageDrafts?.drafts.length ?? 0) > 0
          ? 'flex flex-col gap-2'
          : 'contents'
      }
    >
      {messageDrafts?.drafts.map((draft) => (
        <div key={draft.id} {...marked(draft.id)}>
          <MessageDraftCard
            draft={draft}
            busy={messageDrafts.isResolving}
            onResolve={messageDrafts.resolve}
          />
        </div>
      ))}
      {requests}
      {elicitations.map((item) => (
        <div key={item.question.id} {...marked(item.question.id)}>
          <ElicitationCard item={item} {...streaming} />
        </div>
      ))}
      <p
        key={announcement.id}
        role="status"
        aria-live="polite"
        aria-atomic="true"
        className={
          announcement.onScreen === true ? 'text-xs wrap-anywhere text-text-muted' : 'sr-only'
        }
      >
        {announcement.text}
      </p>
    </div>
  );
}
