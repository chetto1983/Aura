import { AlertCircle } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ConversationRow } from './ConversationRow';
import { MainChatRow } from './MainChatRow';
import { ConversationSelectionRow } from './ConversationBulkActions';
import { DeleteConfirmDialog } from './DeleteConfirmDialog';
import { SearchNoMatches, SearchPending, SearchSnippet } from './SearchPanel';
import type { useConversationList } from './useConversationList';
import { displayTitle, isMain, type Conversation, type SearchResult } from './useConversations';
import { SkeletonBlock } from '@/components/skeleton';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Card } from '@/components/ui/card';

interface ConversationListProps {
  readonly list: ReturnType<typeof useConversationList>;
  readonly activeId: string;
  readonly onSelect: (id: string) => void;
  readonly onOpenHit: (id: string, seq: number) => void;
}

/** The rows, or what stands in their place, and the question a row's delete asks. */
export function ConversationList({ list, activeId, onSelect, onOpenHit }: ConversationListProps) {
  const { t } = useTranslation();
  const {
    searching,
    trimmed,
    isPending,
    isError,
    search,
    matches,
    conversations,
    selection,
    rename,
    archive,
    unarchive,
    pendingDelete,
    setPendingDelete,
  } = list;

  function renderRow(conv: Conversation, hit?: SearchResult) {
    if (isMain(conv)) {
      return (
        <MainChatRow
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
          snippet={hit ? <SearchSnippet content={hit.Content} query={trimmed} /> : undefined}
        />
      );
    }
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
    if (conversations.length === 0) return null;
    return (
      <ul className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto">
        {conversations.map((conv) => renderRow(conv))}
      </ul>
    );
  }

  return (
    <>
      {renderList()}
      <DeleteConfirmDialog
        open={pendingDelete !== null}
        title={pendingDelete ? displayTitle(pendingDelete, t('conversations.untitled')) : ''}
        onConfirm={list.confirmDelete}
        onCancel={() => {
          setPendingDelete(null);
        }}
      />
    </>
  );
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
