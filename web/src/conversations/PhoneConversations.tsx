import { useImperativeHandle, useRef, useState } from 'react';
import { ListFilter, Search } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useCloseRequest } from '../shell/useCloseRequest';
import { usePhoneDrawer } from '../shell/phoneDrawerContext';
import { ConversationBulkActions } from './ConversationBulkActions';
import { ConversationList } from './ConversationList';
import { ConversationListMenu } from './ConversationListMenu';
import { ListHeading } from './ListHeading';
import { MainChatRow } from './MainChatRow';
import type { ConversationSidebarProps } from './ConversationSidebar';
import { SearchPanel } from './SearchPanel';
import { useConversationList } from './useConversationList';
import { useFolded } from './useFolded';
import { Button } from '@/components/ui/button';

// A row's controls are sized for a pointer; a thumb needs 44px.
const THUMB_ROWS =
  '[&_li_button]:min-h-[2.875rem] [&_li_input]:min-h-[2.875rem] [&_li_[aria-haspopup=menu]]:size-[2.875rem]';

// A field a button has just opened takes the keyboard, in the same tap.
function focusOnMount(input: HTMLInputElement | null) {
  input?.focus();
}

/**
 * The conversations in the phone's drawer: the list takes the room, and the drawer's last row
 * holds search between the drawer's two buttons, or the actions of a selection.
 */
export function PhoneConversations({
  activeId,
  onSelect,
  onOpenHit,
  onDeleted,
}: ConversationSidebarProps) {
  const { t } = useTranslation();
  const { more, newChat, onSearching, escapeRef } = usePhoneDrawer();
  const list = useConversationList(onDeleted);
  const { selection } = list;
  const [searchOpen, setSearchOpen] = useState(false);
  const [folded, fold] = useFolded('secondary');
  const shown = !folded || list.searching || selection.selecting;
  const searchRef = useRef<HTMLButtonElement>(null);

  function changeQuery(query: string) {
    list.setQuery(query);
    onSearching(query.trim().length > 0);
  }
  function closeSearch() {
    changeQuery('');
    setSearchOpen(false);
    searchRef.current?.focus();
  }
  useCloseRequest(searchOpen, closeSearch);
  useCloseRequest(selection.selecting, selection.reset);

  useImperativeHandle(escapeRef, () => () => {
    if (selection.selecting) selection.reset();
    else if (searchOpen) closeSearch();
    else return false;
    return true;
  });

  // A page too short for the pages and a list (a phone on its side) stops squeezing the list:
  // both scroll in the drawer, under the last row.
  return (
    <>
      <div className="flex min-h-0 flex-1 flex-col [@media(max-height:26rem)]:flex-none">
        {list.main ? (
          <ul className={`px-3 pt-1 ${THUMB_ROWS}`}>
            <MainChatRow
              conv={list.main}
              selected={list.main.ID === activeId}
              onSelect={onSelect}
            />
          </ul>
        ) : null}
        <div className="flex items-center gap-2 pt-1 pr-2 pl-3">
          {list.searching ? null : (
            <ListHeading label={t('conversations.secondary')} folded={folded} onToggle={fold} />
          )}
          <div className="ml-auto">
            <ConversationListMenu list={list}>
              <ListFilter aria-hidden="true" />
            </ConversationListMenu>
          </div>
        </div>

        <div
          className={`flex min-h-0 flex-1 flex-col gap-2 overflow-hidden px-3 pb-2 ${THUMB_ROWS}`}
        >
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

      <div className="sticky bottom-0 flex shrink-0 flex-col gap-2 border-t border-border bg-bg p-2 pb-[calc(0.5rem+env(safe-area-inset-bottom))] [&_[role=checkbox]]:size-[2.875rem]">
        {searchOpen ? (
          <SearchPanel query={list.query} onQueryChange={changeQuery} inputRef={focusOnMount} />
        ) : null}
        <ConversationBulkActions selection={selection} total={list.conversations.length} />
        {selection.selecting ? null : (
          <div className="flex items-center gap-2">
            {more}
            <Button
              ref={searchRef}
              type="button"
              variant="ghost"
              size="icon"
              aria-label={t('conversations.search.label')}
              aria-expanded={searchOpen}
              onClick={() => {
                if (searchOpen) closeSearch();
                else setSearchOpen(true);
              }}
              className="shrink-0 text-text-muted hover:bg-surface-2 hover:text-text aria-expanded:bg-surface-2 aria-expanded:text-text"
            >
              <Search aria-hidden="true" />
            </Button>
            {newChat}
          </div>
        )}
      </div>
    </>
  );
}
