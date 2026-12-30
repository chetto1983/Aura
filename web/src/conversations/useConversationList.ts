import { useState } from 'react';
import { useConversationSelection } from './useConversationSelection';
import {
  useArchiveConversation,
  useConversations,
  useConversationSearch,
  useDeleteConversation,
  useRenameConversation,
  useUnarchiveConversation,
  isMain,
  type Conversation,
  type SearchResult,
} from './useConversations';

/** What a conversation list holds, however it is laid out: the archive filter, the search, the
 *  selection and the delete that waits for its question. The chat on screen has no dot, whatever was
 *  written in it since the last look (useWrittenElsewhere). */
export function useConversationList(onDeleted?: (id: string) => void, onScreenId = '') {
  const [includeArchived, setIncludeArchived] = useState(false);
  const [pendingDelete, setPendingDelete] = useState<Conversation | null>(null);
  const [query, setQuery] = useState('');
  const trimmed = query.trim();
  const searching = trimmed.length > 0;

  // A hit in an archived thread stays listed while searching.
  const {
    data: listed,
    isPending,
    isLoadingError,
  } = useConversations(includeArchived || searching);
  const data = listed?.map((conv) => (conv.ID === onScreenId ? { ...conv, Unread: false } : conv));
  const search = useConversationSearch(query);
  const rename = useRenameConversation();
  const archive = useArchiveConversation();
  const unarchive = useUnarchiveConversation();
  const remove = useDeleteConversation();

  const matches = searching ? firstHitPerConversation(search.data ?? [], data ?? []) : [];
  // The main chat stands apart: it is not selected, renamed or deleted with the others.
  const main = searching ? undefined : data?.find(isMain);
  const conversations = (searching ? matches.map((match) => match.conv) : (data ?? [])).filter(
    (conv) => !isMain(conv),
  );
  // A channel's chat is not one to select among the others.
  const selectable = conversations.filter((conv) => !conv.Channel);
  const selection = useConversationSelection(selectable, onDeleted);

  return {
    includeArchived,
    showArchived: (next: boolean) => {
      selection.reset();
      setIncludeArchived(next);
    },
    query,
    setQuery,
    trimmed,
    searching,
    isPending,
    // One look that fails leaves the list as it was: the next is on its way.
    isError: isLoadingError,
    search,
    matches,
    main,
    conversations,
    selectable,
    selection,
    rename,
    archive,
    unarchive,
    pendingDelete,
    setPendingDelete,
    confirmDelete: () => {
      const target = pendingDelete;
      if (!target) return;
      remove.mutate(target.ID, {
        // Only a CONFIRMED backend delete resets the pane — a failed DELETE keeps
        // the conversation (and the pane) intact.
        onSuccess: () => onDeleted?.(target.ID),
      });
      setPendingDelete(null);
    },
  };
}

interface SearchMatch {
  readonly conv: Conversation;
  readonly hit: SearchResult;
}

// A hit whose conversation is not listed (deleted since the search ran) has no row.
function firstHitPerConversation(
  hits: readonly SearchResult[],
  conversations: readonly Conversation[],
): SearchMatch[] {
  const byId = new Map(conversations.map((conv) => [conv.ID, conv]));
  const matches = new Map<string, SearchMatch>();
  for (const hit of hits) {
    const conv = byId.get(hit.ConversationID);
    if (conv && !matches.has(conv.ID)) matches.set(conv.ID, { conv, hit });
  }
  return [...matches.values()];
}
