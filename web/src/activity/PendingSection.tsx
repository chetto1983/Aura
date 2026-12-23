import { useQueries } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { approvalQuestion } from '../approvals/approvalQuestion';
import { CONVERSATIONS_KEY, type Conversation } from '../conversations/useConversations';
import { Entry, Section } from './ActivityParts';
import { approvalTitle, present, TONE_LED } from './activityWords';
import { FollowDecision } from './FollowDecision';
import { FollowFailure } from './FollowParts';
import { useAnswerFollow } from './useFollows';
import { usePendingDecisions, type PendingDecision } from './usePendingDecisions';

// Da decidere: every approval, question and message draft waiting for the person, each linked to
// its conversation, where its card is answered; then the expired mail follow-ups, answered here.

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

export function PendingSection() {
  const { t } = useTranslation();
  const { items, isError, followsReadAt } = usePendingDecisions();
  const titleOf = useCachedConversationTitles();
  const nothing = items.length === 0 && !isError;
  const { answer, gone, pending, failure } = useAnswerFollow(followsReadAt, nothing);
  if (nothing && failure === null) return null;
  const follows = items.flatMap((item) => (item.kind === 'follow' ? [item.follow] : []));
  const titleFor = (item: CardDecision): string => {
    if (item.kind === 'approval') {
      const { approval } = item;
      return present(approval.title) ? approvalTitle(approval, t) : approvalQuestion(approval, t);
    }
    const recipient = item.draft.arguments.recipient;
    return typeof recipient === 'string' && recipient.trim() !== ''
      ? t('activity.pendingDraft', { recipient })
      : t('activity.pendingDraftNoRecipient');
  };
  return (
    <Section heading={t('activity.pending')}>
      {isError ? (
        <p role="alert" className="pb-1 text-[0.8125rem] text-danger">
          {t('activity.pendingError')}
        </p>
      ) : null}
      <FollowFailure failure={failure} />
      {items.length === 0 ? null : (
        <ul>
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
            return (
              <Entry
                key={decisionKey(item)}
                led={TONE_LED.attention}
                title={titleFor(item)}
                clampTitle
                line={titleOf(conversationId) ?? t('activity.untitled')}
                href={`/c/${encodeURIComponent(conversationId)}`}
              />
            );
          })}
        </ul>
      )}
    </Section>
  );
}
