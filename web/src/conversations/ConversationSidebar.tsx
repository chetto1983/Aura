import { useId, useState } from 'react';
import { AlertCircle, MessageSquareText } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ConversationRow } from './ConversationRow';
import { ConversationBulkActions, ConversationSelectionRow } from './ConversationBulkActions';
import { useConversationSelection } from './useConversationSelection';
import { DeleteConfirmDialog } from './DeleteConfirmDialog';
import { SearchNoMatches, SearchPanel, SearchPending, SearchSnippet } from './SearchPanel';
import {
  displayTitle,
  useArchiveConversation,
  useConversations,
  useConversationSearch,
  useDeleteConversation,
  useRenameConversation,
  useUnarchiveConversation,
  type Conversation,
  type SearchResult,
} from './useConversations';
import { SkeletonBlock } from '@/components/skeleton';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Card } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty';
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
  const [includeArchived, setIncludeArchived] = useState(false);
  const [pendingDelete, setPendingDelete] = useState<Conversation | null>(null);
  const [query, setQuery] = useState('');
  const trimmed = query.trim();
  const searching = trimmed.length > 0;

  // A hit in an archived thread stays listed while searching.
  const { data, isPending, isError } = useConversations(includeArchived || searching);
  const search = useConversationSearch(query);
  const rename = useRenameConversation();
  const archive = useArchiveConversation();
  const unarchive = useUnarchiveConversation();
  const remove = useDeleteConversation();

  const matches = searching ? firstHitPerConversation(search.data ?? [], data ?? []) : [];
  const conversations = searching ? matches.map((match) => match.conv) : (data ?? []);
  const selection = useConversationSelection(conversations, onDeleted);

  function renderRow(conv: Conversation, hit?: SearchResult) {
    if (selection.selecting) {
      return (
        <ConversationSelectionRow
          key={conv.ID}
          conversation={conv}
          checked={selection.selected.has(conv.ID)}
          disabled={selection.pending}
          onToggle={() => {
            selection.toggle(conv.ID);
          }}
        />
      );
    }
    return (
      <ConversationRow
        key={conv.ID}
        conv={conv}
        selected={conv.ID === activeId}
        onSelect={
          hit
            ? () => {
                onOpenHit(conv.ID, hit.Seq);
              }
            : onSelect
        }
        onRename={(title) => {
          rename.mutate({ id: conv.ID, title });
        }}
        onArchive={() => {
          archive.mutate(conv.ID);
        }}
        onUnarchive={() => {
          unarchive.mutate(conv.ID);
        }}
        onRequestDelete={() => {
          setPendingDelete(conv);
        }}
        snippet={hit ? <SearchSnippet content={hit.Content} query={trimmed} /> : undefined}
      />
    );
  }

  function confirmDelete() {
    const target = pendingDelete;
    if (!target) return;
    remove.mutate(target.ID, {
      // Only a CONFIRMED backend delete resets the pane — a failed DELETE keeps
      // the conversation (and the pane) intact.
      onSuccess: () => onDeleted?.(target.ID),
    });
    setPendingDelete(null);
  }

  function renderList() {
    if (isError) return <ListError message={t('conversations.loadError')} />;
    if (searching) {
      if (matches.length > 0) {
        return (
          <ul className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto">
            {matches.map(({ conv, hit }) => renderRow(conv, hit))}
          </ul>
        );
      }
      if (isPending || search.isFetching) return <SearchPending />;
      // A failed search must not read as "no matches".
      if (search.isError) return <ListError message={t('conversations.search.error')} />;
      return <SearchNoMatches query={trimmed} />;
    }
    if (isPending) return <ConversationListSkeleton label={t('conversations.loading')} />;
    if (conversations.length === 0) {
      return (
        <Empty className="flex-none border border-dashed border-border bg-surface-2/40 py-8">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <MessageSquareText data-icon aria-hidden="true" className="size-5" />
            </EmptyMedia>
            <EmptyTitle className="text-sm">{t('conversations.empty.heading')}</EmptyTitle>
            <EmptyDescription className="text-[0.8125rem]">
              {t('conversations.empty.body')}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      );
    }
    return (
      <ul className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto">
        {groupByRecency(conversations).map((group) => (
          <li key={group.key} className="flex flex-col gap-1">
            <h3 className="px-2 text-[0.8125rem] font-semibold text-text-faint">
              {t(`conversations.recency.${group.key}`)}
            </h3>
            <ul className="flex flex-col gap-1">{group.items.map((conv) => renderRow(conv))}</ul>
          </li>
        ))}
      </ul>
    );
  }

  // The search box sits outside the clipped list area so its focus ring is never cut.
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      <SearchPanel query={query} onQueryChange={setQuery} />
      <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-hidden p-3">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-[0.75rem] font-medium uppercase tracking-wider text-text-faint">
            {t('conversations.heading')}
          </h2>
          <div className="flex items-center gap-2">
            <Checkbox
              id={archiveFilterId}
              checked={includeArchived}
              disabled={selection.pending}
              onCheckedChange={(checked) => {
                selection.reset();
                setIncludeArchived(checked === true);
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

        <ConversationBulkActions selection={selection} total={conversations.length} />

        {renderList()}

        <DeleteConfirmDialog
          open={pendingDelete !== null}
          title={pendingDelete ? displayTitle(pendingDelete, t('conversations.untitled')) : ''}
          onConfirm={confirmDelete}
          onCancel={() => {
            setPendingDelete(null);
          }}
        />
      </div>
    </div>
  );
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

function ListError({ message }: { readonly message: string }) {
  return (
    <Alert variant="destructive" className="bg-surface">
      <AlertCircle data-icon aria-hidden="true" className="size-4" />
      <AlertDescription>{message}</AlertDescription>
    </Alert>
  );
}

function ConversationListSkeleton({ label }: { readonly label: string }) {
  return (
    <div role="status" aria-label={label} className="flex flex-col gap-2">
      {Array.from({ length: 4 }).map((_, index) => (
        <Card key={index} className="gap-2 bg-surface-2/40 p-3">
          <SkeletonBlock height="1rem" radius="md" width="75%" />
          <SkeletonBlock height="0.75rem" radius="md" width="50%" />
        </Card>
      ))}
    </div>
  );
}

type RecencyKey = 'today' | 'yesterday' | 'last7' | 'older';

interface RecencyGroup {
  readonly key: RecencyKey;
  readonly items: Conversation[];
}

function groupByRecency(conversations: readonly Conversation[]): RecencyGroup[] {
  const groups: Record<RecencyKey, Conversation[]> = {
    today: [],
    yesterday: [],
    last7: [],
    older: [],
  };
  const now = new Date();
  const today = startOfDay(now).getTime();
  for (const conv of conversations) {
    const created = new Date(conv.CreatedAt);
    const day = Number.isNaN(created.getTime()) ? 0 : startOfDay(created).getTime();
    const ageDays = Math.floor((today - day) / 86_400_000);
    if (ageDays <= 0) groups.today.push(conv);
    else if (ageDays === 1) groups.yesterday.push(conv);
    else if (ageDays <= 7) groups.last7.push(conv);
    else groups.older.push(conv);
  }
  return (Object.keys(groups) as RecencyKey[])
    .map((key) => ({ key, items: groups[key] }))
    .filter((group) => group.items.length > 0);
}

function startOfDay(date: Date): Date {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate());
}
