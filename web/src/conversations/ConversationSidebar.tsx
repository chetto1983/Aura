import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { ConversationBulkActions } from './ConversationBulkActions';
import { ConversationList } from './ConversationList';
import { MainChatRow } from './MainChatRow';
import { SearchPanel } from './SearchPanel';
import { useConversationList } from './useConversationList';
import { Checkbox } from '@/components/ui/checkbox';
import { Label } from '@/components/ui/label';

// ConversationSidebar is the CHAT-02 conversation manager that replaces the
// AppShell left-aside placeholder labels. It lists conversations recent-first
// (the store orders them), marks the selected row aria-current, hides archived
// rows behind an "include archived" toggle, supports inline rename, archives as
// the reversible primary action (D-07), and routes "Delete permanently" through a
// focus-trapped confirm dialog (T-25-14 — Store.Delete is never called blind).
//
// Titles render as React text nodes (auto-escaped) — never dangerouslySetInnerHTML
// (T-25-15). The active conversation drives the chat lane's threadId (AppShell).
//
// A non-empty search query swaps the grouped list for the conversations with a hit, in
// hit order, as the same rows: selection and bulk actions then cover only those.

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

export function ConversationSidebar({
  activeId,
  onSelect,
  onOpenHit,
  onDeleted,
}: ConversationSidebarProps) {
  const { t } = useTranslation();
  const archiveFilterId = useId();
  const list = useConversationList(onDeleted);
  const { selection } = list;

  // The search box sits outside the clipped list area so its focus ring is never cut.
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      <SearchPanel query={list.query} onQueryChange={list.setQuery} />
      <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-hidden p-3">
        {list.main ? (
          <ul>
            <MainChatRow
              conv={list.main}
              selected={list.main.ID === activeId}
              onSelect={onSelect}
            />
          </ul>
        ) : null}
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-[0.75rem] font-medium uppercase tracking-wider text-text-faint">
            {t('conversations.others')}
          </h2>
          <div className="flex items-center gap-2">
            <Checkbox
              id={archiveFilterId}
              checked={list.includeArchived}
              disabled={selection.pending}
              onCheckedChange={(checked) => {
                list.showArchived(checked === true);
              }}
            />
            <Label
              htmlFor={archiveFilterId}
              className="cursor-pointer text-[0.75rem] font-normal text-text-muted"
            >
              {t('conversations.includeArchived')}
            </Label>
          </div>
        </div>

        <ConversationBulkActions selection={selection} total={list.conversations.length} />

        <ConversationList
          list={list}
          activeId={activeId}
          onSelect={onSelect}
          onOpenHit={onOpenHit}
        />
      </div>
    </div>
  );
}
