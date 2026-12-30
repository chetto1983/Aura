import { useQueries } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../admin/useAdmin';
import { cacheHitPercent, contextPercent, DEFAULT_CONTEXT_WINDOW } from '../chat/footerMetrics';
import { Spinner } from '../components/Spinner';
import {
  CONVERSATION_KEY,
  displayTitle,
  fetchConversation,
  isMain,
  useConversations,
  type Conversation,
} from '../conversations/useConversations';
import { formatCount, formatUsd, formatWholePercent } from './formatNumber';
import { SettingsCard, TextRow } from './SettingsRows';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Item, ItemContent, ItemDescription, ItemTitle } from '@/components/ui/item';

// The figures of the person's own chats, which the chats themselves no longer show (spec
// 2026-12-27, section 1.10), from the totals each chat stores. The list is the person's alone.

/** How many chats, the main one first and then the latest used. */
const RECENT = 20;

export function SpendByChat() {
  const { t } = useTranslation();
  const { data, isError } = useConversations(false);
  const chats = (data ?? []).slice(0, RECENT);
  // How full a chat is comes only with the chat itself: the list is asked too often to read it.
  const fills = useQueries({
    queries: chats.map((chat) => ({
      queryKey: [CONVERSATION_KEY, chat.ID],
      queryFn: ({ signal }: { signal: AbortSignal }) => fetchConversation(chat.ID, signal),
      retry: false,
    })),
  });

  if (data === undefined && isError) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{t('settings.spending.chatsFailed')}</AlertDescription>
      </Alert>
    );
  }
  return (
    <SettingsCard title={t('settings.spending.byChat')}>
      {data === undefined ? (
        <TextRow>
          <span role="status" className="flex items-center gap-3 text-text-muted">
            <Spinner />
            {t('settings.spending.chatsLoading')}
          </span>
        </TextRow>
      ) : chats.length === 0 ? (
        <TextRow>{t('settings.spending.noChats')}</TextRow>
      ) : (
        <div role="list" className="divide-y divide-border">
          {chats.map((chat, i) => (
            <ChatRow key={chat.ID} chat={chat} fill={fills[i]?.data?.LastInputTokens} />
          ))}
        </div>
      )}
    </SettingsCard>
  );
}

function ChatRow({
  chat,
  fill,
}: {
  readonly chat: Conversation;
  /** The tokens of the chat's last request; undefined until the chat is read. */
  readonly fill: number | undefined;
}) {
  const { t, i18n } = useTranslation();
  const window = useCapabilities().contextWindow ?? DEFAULT_CONTEXT_WINDOW;
  const cache = cacheHitPercent(chat.TotalCachedTokens, chat.TotalInputTokens);
  const percent = (value: number | undefined) =>
    value === undefined ? '—' : formatWholePercent(value, i18n.language);
  const context = fill === undefined || fill === 0 ? undefined : contextPercent(fill, window);
  const unpriced = (chat.UnpricedTurns ?? 0) > 0;
  const cost = formatUsd(chat.TotalCostUSD, i18n.language);
  return (
    <Item role="listitem">
      <ItemContent>
        <ItemTitle className="wrap-anywhere">
          {isMain(chat) ? t('conversations.main') : displayTitle(chat, t('conversations.untitled'))}
        </ItemTitle>
        <ItemDescription className="wrap-anywhere">
          {t('settings.spending.chatFigures', {
            tokens: formatCount(chat.TotalInputTokens + chat.TotalOutputTokens, i18n.language),
            cache: percent(cache),
            context: percent(context),
          })}
        </ItemDescription>
      </ItemContent>
      <span data-slot="item-value" className="shrink-0 font-mono text-text">
        {unpriced ? (chat.TotalCostUSD > 0 ? `≥ ${cost}` : t('settings.spending.noPrice')) : cost}
      </span>
    </Item>
  );
}
