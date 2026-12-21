import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { approvalQuestion } from '../approvals/approvalQuestion';
import { CONVERSATIONS_KEY, type Conversation } from '../conversations/useConversations';
import { Entry, Section } from './ActivityParts';
import { TONE_LED } from './activityWords';
import { usePendingDecisions, type PendingDecision } from './usePendingDecisions';

// Da decidere: every approval, question and message draft waiting for the person, each linked to
// its conversation, where its card is answered.

/** The conversation's title from the lists the sidebar already loaded; no read of its own. */
function useCachedConversationTitles(): (conversationId: string) => string | undefined {
  const client = useQueryClient();
  return (conversationId) => {
    for (const [, list] of client.getQueriesData<Conversation[]>({
      queryKey: [CONVERSATIONS_KEY],
    })) {
      const title = Array.isArray(list)
        ? list.find((conversation) => conversation.ID === conversationId)?.Title
        : undefined;
      if (title) return title;
    }
    return undefined;
  };
}

function decisionKey(item: PendingDecision): string {
  return item.kind === 'approval' ? `approval ${item.approval.token}` : `draft ${item.draft.id}`;
}

function conversationOf(item: PendingDecision): string {
  return item.kind === 'approval' ? item.approval.conversation_id : item.draft.conversation_id;
}

export function PendingSection() {
  const { t } = useTranslation();
  const { items, isError } = usePendingDecisions();
  const titleOf = useCachedConversationTitles();
  if (items.length === 0 && !isError) return null;
  const titleFor = (item: PendingDecision): string => {
    if (item.kind === 'approval') return approvalQuestion(item.approval, t);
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
      {items.length === 0 ? null : (
        <ul>
          {items.map((item) => {
            const conversationId = conversationOf(item);
            return (
              <Entry
                key={decisionKey(item)}
                led={TONE_LED.attention}
                title={titleFor(item)}
                meta={titleOf(conversationId) ?? t('activity.untitled')}
                line=""
                href={`/c/${encodeURIComponent(conversationId)}`}
              />
            );
          })}
        </ul>
      )}
    </Section>
  );
}
