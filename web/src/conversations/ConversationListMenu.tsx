import { useEffect, useRef, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import type { useConversationList } from './useConversationList';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';

/** What the list shows and what can be done to several of its chats at once. */
export function ConversationListMenu({
  list,
  children,
}: {
  readonly list: ReturnType<typeof useConversationList>;
  /** The trigger's icon. */
  readonly children: ReactNode;
}) {
  const { t } = useTranslation();
  const { selection } = list;
  const trigger = useRef<HTMLButtonElement>(null);

  // The selection's actions leave with it, and whichever of them had focus.
  const selecting = useRef(selection.selecting);
  useEffect(() => {
    const left = selecting.current && !selection.selecting;
    selecting.current = selection.selecting;
    if (left && document.activeElement === document.body) trigger.current?.focus();
  }, [selection.selecting]);

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          ref={trigger}
          type="button"
          variant="ghost"
          size="icon"
          aria-label={t('conversations.options')}
          title={t('conversations.options')}
          className="size-[44px] shrink-0 text-text-muted hover:bg-surface-2 hover:text-text"
        >
          {children}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuCheckboxItem
          checked={list.includeArchived}
          disabled={selection.pending}
          onCheckedChange={list.showArchived}
          className="min-h-[2.875rem]"
        >
          {t('conversations.includeArchived')}
        </DropdownMenuCheckboxItem>
        <DropdownMenuItem
          inset
          disabled={selection.selecting || list.conversations.length === 0}
          onSelect={selection.start}
          className="min-h-[2.875rem]"
        >
          {t('conversations.bulk.select')}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
