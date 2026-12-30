import type { ComponentType, ReactNode } from 'react';
import { Link, useLocation } from 'react-router';
import { useTranslation } from 'react-i18next';
import { Bookmark, FileText, Folder, Inbox, Tags, Trash2 } from 'lucide-react';
import { DOCUMENT_DESTINATIONS, readDocumentQuery, savedViewHref } from './documentRoute';
import { EMPTY_FILTER } from './documentsApi';
import type { SavedView } from './workspaceApi';
import { SavedViewActions } from './SavedViews';
import { useToCheck, useTotal } from './useDocumentCounts';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

type Destination = (typeof DOCUMENT_DESTINATIONS)[number];

const ICONS: Readonly<Record<Destination, ComponentType<{ className?: string }>>> = {
  library: FileText,
  inbox: Inbox,
  lists: Tags,
  files: Folder,
  trash: Trash2,
};

const ROW = 'flex min-h-[44px] min-w-0 items-center gap-3 rounded-lg px-3 text-sm font-medium';

/** A number beside a name; none for zero, and none while it is not known. */
function Count({ of }: { readonly of: number | undefined }) {
  if (!of) return null;
  return <span className="ml-auto text-xs tabular-nums">{of}</span>;
}

interface NavigationProps {
  readonly identity: string;
  readonly views: readonly SavedView[];
  readonly viewsFailed: boolean;
  readonly onRetryViews: () => void;
  readonly compact?: boolean;
  /** Whether the column is on the page: a hidden one asks for no number. */
  readonly counting: boolean;
  readonly onNavigate: () => void;
}

export function DocumentsNavigation(props: NavigationProps) {
  const { identity, views, compact = false, onNavigate } = props;
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const counting = props.counting && !compact;
  const all = useTotal(identity, EMPTY_FILTER, counting).data;
  const toCheck = useToCheck(identity, counting).data?.total;
  const entry = (destination: Destination, count?: ReactNode) => {
    const Icon = ICONS[destination];
    const label = t(`documents.workspace.${destination}`);
    const page = destination === 'library';
    const current = (page && pathname === '/documents') || pathname === `/documents/${destination}`;
    return (
      <Link
        key={destination}
        to={page ? '/documents' : `/documents/${destination}`}
        title={compact ? label : undefined}
        aria-current={current ? 'page' : undefined}
        onClick={onNavigate}
        className={cn(
          ROW,
          'shrink-0',
          current ? 'bg-info/10 text-info' : 'text-text-muted hover:bg-surface-2 hover:text-text',
        )}
      >
        <Icon aria-hidden="true" className="size-4 shrink-0" />
        <span className={compact ? 'sr-only' : ''}>{label}</span>
        {count}
      </Link>
    );
  };
  return (
    <nav
      aria-label={t('documents.workspace.nav')}
      className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto p-2"
    >
      {entry('library', compact ? null : <Count of={all} />)}
      {entry('inbox', compact ? null : <Count of={toCheck} />)}
      {!compact && props.viewsFailed && (
        <div role="alert" className="px-3 pt-4 text-xs text-text-muted">
          <p className="pb-1">{t('documents.loadFailed')}</p>
          <Button
            variant="outline"
            size="sm"
            className="min-h-[44px] md:min-h-8"
            onClick={props.onRetryViews}
          >
            {t('documents.workspace.retry')}
          </Button>
        </div>
      )}
      {!compact && views.length > 0 && (
        <>
          <p className="px-3 pt-4 pb-1 text-xs text-text-muted">{t('documents.workspace.views')}</p>
          {views.map((view) => (
            <ViewRow
              key={view.id}
              identity={identity}
              view={view}
              counting={counting}
              onNavigate={onNavigate}
            />
          ))}
        </>
      )}
      <div className="mt-auto flex flex-col gap-1 pt-4">
        {DOCUMENT_DESTINATIONS.slice(2).map((destination) => entry(destination))}
      </div>
    </nav>
  );
}

function ViewRow({
  identity,
  view,
  counting,
  onNavigate,
}: {
  readonly identity: string;
  readonly view: SavedView;
  readonly counting: boolean;
  readonly onNavigate: () => void;
}) {
  const count = useTotal(identity, readDocumentQuery(view.query).filter, counting).data;
  return (
    <div
      data-view-row
      className="flex shrink-0 items-center rounded-lg text-text-muted hover:bg-surface-2 hover:text-text"
    >
      <Link to={savedViewHref(view)} onClick={onNavigate} className={cn(ROW, 'flex-1 pr-1')}>
        <Bookmark aria-hidden="true" className="size-4 shrink-0" />
        <span className="min-w-0 py-1 break-words">{view.name}</span>
        <Count of={count} />
      </Link>
      <SavedViewActions identity={identity} view={view} />
    </div>
  );
}
