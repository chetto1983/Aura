import { useLayoutEffect, useRef, useState } from 'react';
import { useQueries } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { focusIsLost } from '../a11y/focusTrap';
import { goneWords } from '../approvals/approvalQuestion';
import { decidedWords, isWaitingCall } from '../approvals/approvalState';
import { useLostEdit } from '../approvals/messageEdits';
import type { Approval, ResolveAction } from '../approvals/useApprovals';
import { CONVERSATIONS_KEY, type Conversation } from '../conversations/useConversations';
import { Entry, Section } from './ActivityParts';
import { TONE_LED, waitingTitle } from './activityWords';
import { FollowDecision } from './FollowDecision';
import { FollowFailure } from './FollowParts';
import { PendingRow } from './PendingRow';
import { useAnswerFollow } from './useFollows';
import { usePendingDecisions, type PendingDecision } from './usePendingDecisions';

// Da decidere: every approval, question and message draft waiting for the person, then the expired
// mail follow-ups. A tool approval and a follow-up are answered here; a question and a draft lead to
// their conversation, where their card is.

/**
 * The conversation's title from the lists the sidebar loads, archived or not. The observers are
 * disabled: they never fetch, and re-render the section when a list fills or changes.
 */
function useCachedConversationTitles(): (conversationId: string) => string | undefined {
  const lists = useQueries({
    queries: [false, true].map((archived) => ({
      queryKey: [CONVERSATIONS_KEY, archived],
      enabled: false,
    })),
    combine: (results) => results.map((result) => result.data as Conversation[] | undefined),
  });
  return (conversationId) => {
    for (const list of lists) {
      const title = Array.isArray(list)
        ? list.find((conversation) => conversation.ID === conversationId)?.Title
        : undefined;
      if (title) return title;
    }
    return undefined;
  };
}

type CardDecision = Exclude<PendingDecision, { kind: 'follow' }>;

function decisionKey(item: CardDecision): string {
  return item.kind === 'approval' ? `approval ${item.approval.token}` : `draft ${item.draft.id}`;
}

function conversationOf(item: CardDecision): string {
  return item.kind === 'approval' ? item.approval.conversation_id : item.draft.conversation_id;
}

/** After an answer here, once its row has left the list: the focus went with it, and goes to the row
 *  that took its place, or to the panel after the last one. */
function useFocusAfterAnswer(waiting: readonly string[]) {
  const list = useRef<HTMLUListElement>(null);
  const answered = useRef<{ token: string; at: number; panel: HTMLElement | null }>(undefined);
  useLayoutEffect(() => {
    const last = answered.current;
    if (last === undefined || waiting.includes(last.token)) return;
    answered.current = undefined;
    // A second click on the button, disabled by then, gives it to the panel.
    if (!focusIsLost() && document.activeElement !== last.panel) return;
    const rows = list.current?.querySelectorAll<HTMLElement>('[aria-expanded]');
    (rows?.[Math.min(last.at, rows.length - 1)] ?? last.panel)?.focus();
  }, [waiting]);
  const follow = (token: string) => {
    const panel = list.current?.closest<HTMLElement>('[role="tabpanel"]') ?? null;
    answered.current = { token, at: waiting.indexOf(token), panel };
  };
  return { list, follow };
}

export function PendingSection() {
  const { t } = useTranslation();
  const { items, waitingCalls, isError, followsReadAt } = usePendingDecisions();
  const { list, follow } = useFocusAfterAnswer(waitingCalls);
  const [open, setOpen] = useState<Approval>();
  const [said, setSaid] = useState({ text: '', onScreen: false });
  const lost = useLostEdit(open === undefined ? [] : [open.token]);
  if (open !== undefined && !waitingCalls.includes(open.token)) {
    setOpen(undefined);
    // Nothing else would tell the person that the text they were changing may have left as it was.
    if (lost !== undefined) setSaid({ text: goneWords(open, t), onScreen: true });
  }
  const answered = (approval: Approval, action: ResolveAction) => {
    const [state, words] =
      action === 'accept'
        ? (['approved', 'approval.card.answered'] as const)
        : (['declined', 'approval.card.declined'] as const);
    setSaid({ text: t(decidedWords(approval, state, words)), onScreen: false });
    follow(approval.token);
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
                    href={`/c/${encodeURIComponent(conversationId)}`}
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
