import { lazy, Suspense, useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { Navigate, useLocation, useNavigate, useParams, useSearchParams } from 'react-router';
import { useTranslation } from 'react-i18next';
import { Files, PanelLeftClose, PanelLeftOpen } from 'lucide-react';
import { DocumentsNavigation } from './DocumentsNavigation';
import { DocumentsPending, DocumentsPhoneBar } from './DocumentsPhoneBar';
import { useDocumentUploads } from './useDocumentUploads';
import { useMovedWatch } from './movedAway';
import { useIngestion, useSavedViews } from './useDocumentWorkspace';
import { useWideView } from './useWideView';
import type { ListPlace } from './DocumentsWorkspace';
import {
  DOCUMENT_DESTINATIONS,
  documentHref,
  openedFromList,
  readDocumentQuery,
  resultHref,
  writeDocumentQuery,
} from './documentRoute';
import { EMPTY_FILTER, withField } from './documentsApi';
import { TrashUndoToast } from './DocumentTrash';
import type { TrashOutcome } from './trashPicked';
import { ShortcutsSheet } from '@/components/ShortcutsSheet';
import type { ShortcutArea } from '@/lib/shortcuts';
import { Drawer } from '@/shell/Drawer';
import { Button } from '@/components/ui/button';
import { useCapabilities } from '@/admin/useAdmin';

const DocumentsWorkspace = lazy(() => import('./DocumentsWorkspace'));
const FilesWorkspace = lazy(() => import('@/files/FilesWorkspace'));
const ListsPage = lazy(() =>
  import('./ListsPage').then((module) => ({ default: module.ListsPage })),
);
const DocumentDetail = lazy(() =>
  import('./DocumentDetail').then((module) => ({ default: module.DocumentDetail })),
);
const DocumentTrash = lazy(() =>
  import('./DocumentTrash').then((module) => ({ default: module.DocumentTrash })),
);
function shortcutArea(destination: string): ShortcutArea {
  if (destination === 'document') return 'documents.detail';
  if (destination === 'library') return 'documents.list';
  return 'global';
}

/** Below `lg` the column is not on the page: its drawer holds it. */
const NARROW = '(max-width: 63.999rem)';

/** The words after /documents/ that have a page; any other was once one, and leads to the list. */
const PAGES: readonly string[] = ['', 'document', ...DOCUMENT_DESTINATIONS];

interface DocumentsSurfaceProps {
  readonly mobileMenu?: ReactNode;
  /** Writes a question in the main chat, unsent. */
  readonly onAskAura: (question: string) => void;
}

export default function DocumentsSurface(props: DocumentsSurfaceProps) {
  // The cockpit mounts only with /api/me answered, so the identity is known here.
  const { identityId } = useCapabilities();
  return <Surface key={identityId} identity={identityId} {...props} />;
}
function Surface({
  identity,
  mobileMenu,
  onAskAura,
}: DocumentsSurfaceProps & { readonly identity: string }) {
  const { t } = useTranslation();
  const location = useLocation();
  const { pathname, search } = location;
  const state: unknown = location.state;
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const { '*': tail = '' } = useParams();
  const destination = tail.split('/')[0] ?? '';
  const listing = destination === '' || destination === 'library' || destination === 'inbox';
  const docId = destination === 'document' ? tail.slice('document/'.length) : '';
  // An open document has the whole page: its own first line is the way back.
  const reading = destination === 'document';
  const [drawer, setDrawer] = useState(false);
  const [compact, setCompact] = useState(false);
  // Numbered, so that each outcome gets its own time on the screen.
  const [trashed, setTrashed] = useState<{ outcome: TrashOutcome; at: number } | null>(null);
  const showTrashed = useCallback((outcome: TrashOutcome) => {
    setTrashed((last) => ({ outcome, at: (last?.at ?? 0) + 1 }));
  }, []);
  const closeUndo = useCallback(() => {
    setTrashed(null);
  }, []);
  const views = useSavedViews(identity);
  useIngestion(identity);
  const uploads = useDocumentUploads(identity);
  useMovedWatch(identity);
  const wide = useWideView(NARROW);
  const placeRef = useRef<ListPlace | null>(null);
  // What was seen understood goes once the person has left the list.
  useEffect(() => {
    if (!listing) uploads.forgetSeen();
  });
  const query = readDocumentQuery(params.toString());
  const nav = (counting: boolean, narrow: boolean) => (
    <DocumentsNavigation
      identity={identity}
      views={views.data ?? []}
      viewsFailed={views.isError}
      onRetryViews={() => {
        void views.refetch();
      }}
      compact={narrow}
      counting={counting}
      onNavigate={() => {
        setDrawer(false);
      }}
    />
  );
  // Back to where the paper was opened from; a paper opened by its address has no step behind it.
  const leavePaper = () => {
    if (openedFromList(state)) void navigate(-1);
    else void navigate(resultHref(params));
  };
  let content: ReactNode;
  switch (destination) {
    case '':
    case 'library':
    case 'inbox':
      content = (
        <DocumentsWorkspace
          uploads={uploads}
          placeRef={placeRef}
          onAskAura={onAskAura}
          onTrashed={showTrashed}
        />
      );
      break;
    case 'lists':
      content = (
        <ListsPage
          onClose={() => {
            void navigate('/documents');
          }}
          onFilter={(field, id) => {
            void navigate(
              `/documents?${writeDocumentQuery({ ...query, filter: withField({ ...EMPTY_FILTER, fileType: 'all' }, 'include', field, id), page: { ...query.page, offset: 0 } })}`,
            );
          }}
        />
      );
      break;
    case 'files':
      content = <FilesWorkspace />;
      break;
    case 'trash':
      content = <DocumentTrash />;
      break;
    case 'document':
      content = (
        <DocumentDetail
          id={docId}
          onClose={leavePaper}
          onTrashed={(doc) => {
            showTrashed({ moved: [doc], failed: 0 });
            leavePaper();
          }}
          onRenamed={(id) => {
            const from = params.get('from') ?? '/documents/library';
            void navigate(documentHref(id, from, query), { replace: true, state });
          }}
          onOpen={(id, offset) => {
            void navigate(
              documentHref(id, params.get('from') ?? '/documents/library', {
                ...query,
                page: { ...query.page, offset: offset ?? query.page.offset },
              }),
              // Back from any paper walked to is the list, not the paper before.
              { replace: true, state },
            );
          }}
        />
      );
      break;
    default:
      content = null;
  }
  if (!PAGES.includes(destination)) {
    return <Navigate replace to={{ pathname: '/documents', search }} />;
  }
  const waiting = (
    <p role="status" className="p-6">
      {t('documents.loading')}
    </p>
  );
  return (
    <div
      className="flex h-full min-h-0 min-w-0 bg-bg"
      onDragOver={(event) => {
        if (destination === 'files') return;
        if (event.dataTransfer.types.includes('Files')) event.preventDefault();
      }}
      onDrop={(event) => {
        if (destination === 'files') return;
        if (!event.dataTransfer.files.length) return;
        event.preventDefault();
        uploads.add(Array.from(event.dataTransfer.files));
      }}
    >
      {!reading && (
        <aside
          className={`${compact ? 'w-16' : 'w-60'} hidden shrink-0 flex-col border-r border-border bg-surface lg:flex`}
        >
          <div className="flex h-14 items-center justify-between border-b border-border px-3">
            {!compact && (
              <span className="font-display text-lg font-semibold">{t('documents.title')}</span>
            )}
            <Button
              variant="ghost"
              size="icon"
              aria-label={t(`documents.workspace.${compact ? 'expand' : 'collapse'}`)}
              onClick={() => {
                setCompact(!compact);
              }}
            >
              {compact ? <PanelLeftOpen /> : <PanelLeftClose />}
            </Button>
          </div>
          {nav(wide, compact)}
        </aside>
      )}
      <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        {!reading && (
          <DocumentsPhoneBar>
            {mobileMenu}
            {/* Each page says its own name: this row is the way to the others. */}
            <Button
              variant="ghost"
              className="min-h-11"
              onClick={() => {
                setDrawer(true);
              }}
            >
              <Files aria-hidden="true" data-icon="inline-start" />
              {t('documents.workspace.nav')}
            </Button>
          </DocumentsPhoneBar>
        )}
        <Suspense
          fallback={
            reading ? <DocumentsPending mobileMenu={null}>{waiting}</DocumentsPending> : waiting
          }
        >
          <div
            className="min-h-0 min-w-0 flex-1 overflow-hidden"
            data-document-destination={pathname}
          >
            {content}
          </div>
        </Suspense>
      </div>
      <ShortcutsSheet area={shortcutArea(listing ? 'library' : destination)} />
      {trashed && (
        <TrashUndoToast
          key={trashed.at}
          outcome={trashed.outcome}
          // On a phone an open paper has its buttons at the bottom.
          high={reading}
          onDone={closeUndo}
        />
      )}
      <Drawer
        open={drawer}
        side="left"
        title={t('documents.title')}
        onClose={() => {
          setDrawer(false);
        }}
      >
        {nav(true, false)}
      </Drawer>
    </div>
  );
}
