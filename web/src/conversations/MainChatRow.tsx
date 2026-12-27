import { useId, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { RowTime } from './RowTime';
import { UnreadDot } from './UnreadDot';
import { describedBy, type Conversation } from './useConversations';
import { Button } from '@/components/ui/button';

/** The main chat's row. It takes no rename, archive or delete, so it has no menu and no checkbox. */
export function MainChatRow({
  conv,
  selected,
  onSelect,
  snippet,
}: {
  readonly conv: Conversation;
  readonly selected: boolean;
  readonly onSelect: (id: string) => void;
  /** A search hit's matched text, shown under the title while the list is filtered. */
  readonly snippet?: ReactNode;
}) {
  const snippetId = useId();
  const timeId = useId();
  const unreadId = useId();
  const { t } = useTranslation();
  const label = t('conversations.main');
  return (
    <li className="group">
      <Button
        type="button"
        variant="ghost"
        onClick={() => {
          onSelect(conv.ID);
        }}
        aria-current={selected ? 'true' : undefined}
        aria-label={label}
        aria-describedby={snippet ? snippetId : describedBy(conv, timeId, unreadId)}
        className={`h-auto min-h-[44px] w-full flex-col items-stretch justify-center gap-0.5 rounded-md px-2 py-1.5 text-left text-[0.8125rem] font-medium ${
          selected ? 'bg-surface-2 text-text' : 'text-text hover:bg-surface-2/70'
        }`}
      >
        <span className="flex items-baseline gap-2">
          <span className="min-w-0 flex-1 truncate">{label}</span>
          {!snippet && conv.LastActiveAt ? <RowTime at={conv.LastActiveAt} id={timeId} /> : null}
          {!snippet && conv.Unread ? <UnreadDot id={unreadId} className="self-center" /> : null}
        </span>
        {snippet ? (
          <span
            id={snippetId}
            className="line-clamp-2 whitespace-normal font-normal text-text-muted"
          >
            {snippet}
          </span>
        ) : null}
      </Button>
    </li>
  );
}
