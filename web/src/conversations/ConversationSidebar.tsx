import { Ellipsis, Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ConversationBulkActions } from './ConversationBulkActions';
import { ConversationList } from './ConversationList';
import { ConversationListMenu } from './ConversationListMenu';
import { ListHeading } from './ListHeading';
import { MainChatRow } from './MainChatRow';
import { SearchPanel } from './SearchPanel';
import { useConversationList } from './useConversationList';
import { useFolded } from './useFolded';
import { Button } from '@/components/ui/button';

// The conversations of the rail and of a tablet's drawer: search and the list's menu, the main
// chat, then the secondary chats, latest first. A search puts its hits in place of both.
//
// Titles render as React text nodes (auto-escaped), never dangerouslySetInnerHTML (T-25-15).
// "Delete permanently" asks first (T-25-14: Store.Delete is never called blind).

export interface ConversationSidebarProps {
  /** The active conversation id (aria-current row); empty when none selected. */
  readonly activeId: string;
  /** Select a conversation → the chat lane POSTs against it. */
  readonly onSelect: (id: string) => void;
  /** Open a search result's thread with the matched turn at `seq` in view. */
  readonly onOpenHit: (id: string, seq: number) => void;
  /** Fires after a hard delete SUCCEEDS, with the deleted id — AppShell resets
   *  the main pane when the ACTIVE conversation was deleted (operator report:
   *  the pane kept rendering a deleted thread and sends hit thread-not-found). */
  readonly onDeleted?: (id: string) => void;
}

interface SidebarProps extends ConversationSidebarProps {
  readonly onNew: () => void;
}

export function ConversationSidebar({
  activeId,
  onSelect,
  onOpenHit,
  onDeleted,
  onNew,
}: SidebarProps) {
  const { t } = useTranslation();
  const list = useConversationList(onDeleted);
  const { selection } = list;
  const [folded, fold] = useFolded('secondary');
  const shown = !folded || list.searching || selection.selecting;

  // The search box sits outside the clipped list area so its focus ring is never cut.
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      <div className="flex items-start gap-1">
        <div className="min-w-0 flex-1">
          <SearchPanel query={list.query} onQueryChange={list.setQuery} />
        </div>
        <ConversationListMenu list={list}>
          <Ellipsis aria-hidden="true" className="size-4" />
        </ConversationListMenu>
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-1 overflow-hidden p-0.5">
        {list.main ? (
          <ul>
            <MainChatRow
              conv={list.main}
              selected={list.main.ID === activeId}
              onSelect={onSelect}
            />
          </ul>
        ) : null}
        {list.searching ? null : (
          <div className="flex items-center justify-between gap-2">
            <ListHeading label={t('conversations.secondary')} folded={folded} onToggle={fold} />
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label={t('conversations.new')}
              title={t('conversations.new')}
              onClick={onNew}
              className="size-[44px] text-text-muted hover:bg-surface-2 hover:text-text"
            >
              <Plus aria-hidden="true" />
            </Button>
          </div>
        )}

        <ConversationBulkActions selection={selection} total={list.conversations.length} />

        {shown ? (
          <ConversationList
            list={list}
            activeId={activeId}
            onSelect={onSelect}
            onOpenHit={onOpenHit}
          />
        ) : null}
      </div>
    </div>
  );
}
