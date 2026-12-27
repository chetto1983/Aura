import { useTranslation } from 'react-i18next';
import { useMainChatQuery } from '../conversations/useConversations';
import { Button } from '@/components/ui/button';

/** The figure of a chat that is still loading. */
export function ChatWait() {
  const { t } = useTranslation();
  return (
    <div role="status" className="grid h-full place-items-center text-sm text-text-muted">
      {t('conversations.loading')}
    </div>
  );
}

/** What `/` shows until the list has named the main chat. It offers no composer: a message sent
 *  from here would start another chat. */
export function MainChatWait() {
  const { t } = useTranslation();
  const { failed, retry } = useMainChatQuery();
  if (!failed) return <ChatWait />;
  return (
    <div role="alert" className="flex h-full flex-col items-center justify-center gap-3 px-4">
      <p className="text-center text-sm text-text-muted">{t('conversations.mainLoadError')}</p>
      <Button type="button" variant="outline" onClick={retry} className="min-h-[44px]">
        {t('conversations.retry')}
      </Button>
    </div>
  );
}
