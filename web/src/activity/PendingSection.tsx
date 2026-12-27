import { useLayoutEffect, useRef, useState } from 'react';
import { useQueries } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { focusIsLost } from '../a11y/focusTrap';
import { goneWords } from '../approvals/approvalQuestion';
import { isWaitingCall, outcomeWords, type AnswerOutcome } from '../approvals/approvalState';
import { useLostEdit } from '../approvals/messageEdits';
import type { Approval } from '../approvals/useApprovals';
import { APPROVALS_PANEL_ATTRIBUTE } from '../chat/useApprovalFocus';
import { CONVERSATIONS_KEY, isMain, type Conversation } from '../conversations/useConversations';
import { Entry, Section } from './ActivityParts';
import { TONE_LED, waitingTitle } from './activityWords';
import { FollowDecision } from './FollowDecision';
import { FollowFailure } from './FollowParts';
import { PendingRow } from './PendingRow';
import { useAnswerFollow } from './useFollows';
import { conversationOf, usePendingDecisions, type CardDecision } from './usePendingDecisions';

// Da decidere: every approval, question and message draft waiting for the person, then the expired
// mail follow-ups. A tool approval and a follow-up are answered here; a question and a draft lead to
// their conversation, where their card is.

/**
 * The conversation's title from the lists the sidebar loads, archived or not. The observers are
 * disabled: they never fetch, and re-render the section when a list fills or changes.
 */
function useCachedConversationTitles(): (conversationId: string) => string | undefined {
  const { t } = useTranslation();
  const lists = useQueries({
    queries: [false, true].map((archived) => ({
      queryKey: [CONVERSATIONS_KEY, archived],
      enabled: false,
    })),
    combine: (results) => results.map((result) => result.data as Conversation[] | undefined),
  });
  return (conversationId) => {
    for (const list of lists) {
      const found = Array.isArray(list)
        ? list.find((conversation) => conversation.ID === conversationId)
        : undefined;
      if (found && isMain(found)) return t('conversations.main');
      if (found?.Title) return found.Title;
    }
    return undefined;
  };
}

function decisionKey(item: CardDecision): string {
  return item.kind === 'approval' ? `approval ${item.approval.token}` : `draft ${item.draft.id}`;
}

const holds = (rows: readonly Approval[], token: string) =>
  rows.some((approval) => approval.token === token);

/** After an answer here, once its row has left the list: the focus went with it, and goes to the row
 *  that took its place, or to the panel after the last one. The list can come before the reply. */
function useFocusAfterAnswer(waiting: readonly Approval[]) {
  const list = useRef<HTMLUListElement>(null);
  const answered = useRef<{ token: string; at: number; panel: HTMLElement | null }>(undefined);
  useLayoutEffect(() => {
    const last = answered.current;
    if (last === undefined || holds(waiting, last.token)) return;
    answered.current = undefined;
    // A second click on the button, disabled by then, gives it to the panel.
    if (!focusIsLost() && document.activeElement !== last.panel) return;
    const rows = list.current?.querySelectorAll<HTMLElement>('[aria-expanded]');
    (rows?.[Math.min(last.at, rows.length - 1)] ?? last.panel)?.focus();
  }, [waiting]);
  const follow = (token: string) => {
    // A desktop's tab, else the panel itself: a phone's has no tabs.
    const panel =
      list.current?.closest<HTMLElement>(`[role="tabpanel"], [${APPROVALS_PANEL_ATTRIBUTE}]`) ??
      null;
    const at = waiting.findIndex((approval) => approval.token === token);
    answered.current = { token, at, panel };
  };
  const unfollow = (token: string) => {
    if (answered.current?.token === token) answered.current = undefined;
  };
  return { list, follow, unfollow };
}

export function PendingSection() {
  const { t } = useTranslation();
  const { items, waitingCalls, isError, followsReadAt } = usePendingDecisions();
  const { list, follow, unfollow } = useFocusAfterAnswer(waitingCalls);
  const [open, setOpen] = useState<Approval>();
  const [said, setSaid] = useState({ text: '', onScreen: false });
  const [seen, setSeen] = useState(waitingCalls);
  const lost = useLostEdit(seen.map(({ token }) => token));
  if (seen !== waitingCalls) {
    setSeen(waitingCalls);
    if (open !== undefined && !holds(waitingCalls, open.token)) setOpen(undefined);
    // Nothing else would tell the person that the text they were changing may have left as it was.
    const written = seen.find(({ token }) => token === lost && !holds(waitingCalls, token));
    if (written !== undefined) setSaid({ text: goneWords(written, t), onScreen: true });
  }
  const answered = (approval: Approval, outcome: AnswerOutcome) => {
    // The thread says what became of one that the person stopped.
    const text = outcome === 'stopping' ? '' : t(outcomeWords(approval, outcome));
    setSaid({ text, onScreen: false });
  };
  const titleOf = useCachedConversationTitles();
  const nothing = items.length === 0 && !isError;
  const { answer, gone, pending, failure } = useAnswerFollow(followsReadAt, nothing);
  const follows = items.flatMap((item) => (item.kind === 'follow' ? [item.follow] : []));
  const titleFor = (item: CardDecision): string => {
    if (item.kind === 'approval') return waitingTitle(item.approval, t);
    const recipient = item.draft.arguments.recipient;
    return typeof recipient === 'string' && recipient.trim() !== ''
      ? t('activity.pendingDraft', { recipient })
      : t('activity.pendingDraftNoRecipient');
  };
  return (
    <>
      {/* In its own place, so that what it says outlives the section after the last answer. */}
      <p
        role="status"
        className={said.onScreen ? 'px-4 py-2 text-xs wrap-anywhere text-text-muted' : 'sr-only'}
      >
        {said.text}
      </p>
      {nothing && failure === null ? null : (
        <Section heading={t('activity.pending')}>
          {isError ? (
            <p role="alert" className="pb-1 text-[0.8125rem] text-danger">
              {t('activity.pendingError')}
            </p>
          ) : null}
          <FollowFailure failure={failure} />
          {items.length === 0 ? null : (
            <ul ref={list}>
              {items.map((item) => {
                if (item.kind === 'follow') {
                  const { follow } = item;
                  const asked = follow.conversation_id;
                  return (
                    <FollowDecision
                      key={`follow ${String(follow.id)}`}
                      follow={follow}
                      all={follows}
                      conversationTitle={
                        asked === null ? '' : (titleOf(asked) ?? t('activity.untitled'))
                      }
                      busy={pending.includes(follow.id)}
                      answer={answer}
                      gone={gone}
                    />
                  );
                }
                const conversationId = conversationOf(item);
                const conversationTitle = titleOf(conversationId) ?? t('activity.untitled');
                if (item.kind === 'approval' && isWaitingCall(item.approval)) {
                  const { approval } = item;
                  const isOpen = open?.token === approval.token;
                  return (
                    <PendingRow
                      key={decisionKey(item)}
                      approval={approval}
                      conversationTitle={conversationTitle}
                      open={isOpen}
                      onToggle={() => {
                        setSaid({ text: '', onScreen: false });
                        setOpen(isOpen ? undefined : approval);
                      }}
                      onAnswering={follow}
                      onFailed={unfollow}
                      onAnswered={answered}
                    />
                  );
                }
                return (
                  <Entry
                    key={decisionKey(item)}
                    led={TONE_LED.attention}
                    title={titleFor(item)}
                    clampTitle
                    line={conversationTitle}
                    conversationId={conversationId}
                  />
                );
              })}
            </ul>
          )}
        </Section>
      )}
    </>
  );
}
