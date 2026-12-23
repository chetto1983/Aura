import { SquarePen } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ConversationSidebar } from '../conversations/ConversationSidebar';
import { Button } from '@/components/ui/button';

interface ChatNavigationProps {
  readonly creating: boolean;
  readonly onNew: () => void;
  readonly activeId: string;
  readonly onSelect: (id: string) => void;
  readonly onOpenHit: (id: string, seq: number) => void;
  readonly onDeleted: (id: string) => void;
}

/** "New chat" over the conversation list, as the rail and the drawer both show it. */
export function ChatNavigation({ creating, onNew, ...list }: ChatNavigationProps) {
  const { t } = useTranslation();
  return (
    <>
      <Button
        type="button"
        variant="ghost"
        disabled={creating}
        aria-busy={creating}
        onClick={onNew}
        className="h-11 min-h-11 w-full justify-start rounded-lg bg-surface-2 px-3 text-[14px] font-semibold text-text hover:bg-surface-3"
      >
        <SquarePen data-icon="inline-start" aria-hidden="true" focusable="false" />
        {creating ? t('conversations.newPending') : t('conversations.new')}
      </Button>
      <ConversationSidebar {...list} />
    </>
  );
}
