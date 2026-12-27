import type { ReactNode } from 'react';
import { AlertCircle, Send } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ConversationRow } from './ConversationRow';
import { ListHeading } from './ListHeading';
import { MainChatRow } from './MainChatRow';
import { ConversationSelectionRow } from './ConversationBulkActions';
import { DeleteConfirmDialog } from './DeleteConfirmDialog';
import { SearchNoMatches, SearchPending, SearchSnippet } from './SearchPanel';
import type { useConversationList } from './useConversationList';
import { useFolded } from './useFolded';
import { displayTitle, isMain, type Conversation, type SearchResult } from './useConversations';
import { SkeletonBlock } from '@/components/skeleton';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Card } from '@/components/ui/card';

const SCROLLS = 'flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto';

interface ConversationListProps {
  readonly list: ReturnType<typeof useConversationList>;
  readonly activeId: string;
  readonly onSelect: (id: string) => void;
  readonly onOpenHit: (id: string, seq: number) => void;
  /** What stands beside the secondary chats' heading. */
  readonly action?: ReactNode;
  /** What a selection of them does, under that heading. */
  readonly panel?: ReactNode;
}

/**
 * The channels and the secondary chats under their headings, or a search's hits in place of both,
 * and the question a row's delete asks.
 */
export function ConversationList({
  list,
  activeId,
  onSelect,
  onOpenHit,
  action,
  panel,
}: ConversationListProps) {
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
  const [channelsFolded, foldChannels] = useFolded('channels');
  const [othersFolded, foldOthers] = useFolded('secondary');
  const channels = conversations.filter((conv) => conv.Channel);
  const others = conversations.filter((conv) => !conv.Channel);
  // Its title is not shown: the row is the channel's, told from another by the account's name.
  const channelName = (conv: Conversation) => {
    if (!conv.Channel) return undefined;
    return channels.length > 1 && conv.ChannelAccount
      ? `Telegram · ${conv.ChannelAccount}`
      : 'Telegram';
  };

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
    if (selection.selecting && !conv.Channel) {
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
        name={channelName(conv)}
        icon={conv.Channel ? <Send aria-hidden="true" /> : undefined}
        selected={conv.ID === activeId}
        onSelect={
          hit
            ? () => {
                onOpenHit(conv.ID, hit.Seq);
              }
            : onSelect
        }
        onRename={
          conv.Channel
            ? undefined
            : (title) => {
                rename.mutate({ id: conv.ID, title });
              }
        }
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

  function renderSearch() {
    if (isError) return <ListError message={t('conversations.loadError')} />;
    if (matches.length > 0) {
      return (
        <ul data-chat-list className={SCROLLS}>
          {matches.map(({ conv, hit }) => renderRow(conv, hit))}
        </ul>
      );
    }
    if (isPending || search.isFetching) return <SearchPending />;
    // A failed search must not read as "no matches".
    if (search.isError) return <ListError message={t('conversations.search.error')} />;
    return <SearchNoMatches query={trimmed} />;
  }

  function renderRows(rows: readonly Conversation[]) {
    return rows.map((conv) => renderRow(conv));
  }

  function renderOthers() {
    if (isError) return <ListError message={t('conversations.loadError')} />;
    if (isPending) return <ConversationListSkeleton label={t('conversations.loading')} />;
    if (others.length === 0 || (othersFolded && !selection.selecting)) return null;
    // The secondary chats alone scroll: their heading stays in view.
    return (
      <ul data-chat-list className={SCROLLS}>
        {renderRows(others)}
      </ul>
    );
  }

  return (
    <>
      {!searching && channels.length > 0 ? (
        <>
          <ListHeading
            label={t('conversations.channels')}
            folded={channelsFolded}
            onToggle={foldChannels}
          />
          {channelsFolded ? null : <ul className="flex flex-col gap-1">{renderRows(channels)}</ul>}
        </>
      ) : null}
      {!searching || action ? (
        <div className="flex shrink-0 items-center gap-2">
          {searching ? null : (
            <ListHeading
              label={t('conversations.secondary')}
              folded={othersFolded}
              onToggle={foldOthers}
            />
          )}
          <div className="ml-auto">{action}</div>
        </div>
      ) : null}
      {panel}
      {searching ? renderSearch() : renderOthers()}
      <DeleteConfirmDialog
        open={pendingDelete !== null}
        title={
          pendingDelete
            ? (channelName(pendingDelete) ??
              displayTitle(pendingDelete, t('conversations.untitled')))
            : ''
        }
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
