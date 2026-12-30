import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../admin/useAdmin';
import {
  useConversation,
  useConversationRotEvents,
  type RotEvent,
} from '../conversations/useConversations';
import {
  contextPercent,
  DEFAULT_CONTEXT_WINDOW,
  totalCompactionFailurePairs,
} from './footerMetrics';

const NEARLY_FULL_PERCENT = 85;

/** The one figure a chat still says: that it is nearly full, or could not be shortened. Read from
 *  the stored chat, which the end of every run reads again. */
export function ChatNearlyFull({ threadId }: { readonly threadId: string }) {
  const { t } = useTranslation();
  const used = useConversation(threadId).data?.LastInputTokens ?? 0;
  const read: unknown = useConversationRotEvents(threadId).data;
  // A body that is no list says nothing about the chat, and must not take the chat down.
  const events = Array.isArray(read) ? (read as readonly RotEvent[]) : [];
  const window = useCapabilities().contextWindow ?? DEFAULT_CONTEXT_WINDOW;
  const full =
    contextPercent(used, window) >= NEARLY_FULL_PERCENT || totalCompactionFailurePairs(events) > 0;
  if (!full) return null;
  return (
    <p role="status" className="px-3 py-1 text-[0.75rem] text-warning sm:px-4">
      {t('chat.nearlyFull')}
    </p>
  );
}
