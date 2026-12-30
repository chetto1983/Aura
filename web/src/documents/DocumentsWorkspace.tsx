import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type RefObject,
} from 'react';
import { useLocation, useNavigate } from 'react-router';
import { useTranslation } from 'react-i18next';
import { ChevronLeft, ChevronRight, LayoutGrid, List } from 'lucide-react';
import { PageHeading } from '../shell/PageHeading';
import { EMPTY_FILTER, withField, type DocumentsFilter } from './documentsApi';
import { BulkBar } from './BulkBar';
import { BulkConfirmDialog } from './BulkConfirmDialog';
import { TrashConfirmDialog } from './TrashConfirmDialog';
import { FilterBar } from './FilterBar';
import { useBulkEdit } from './useBulkEdit';
import { readShownFields, saveDisplay, saveShownFields } from './documentsPrefs';
import { isNarrowed } from './documentsModel';
import { useDocumentLists } from './useDocumentLists';
import { useLibraryPage } from './useLibraryPage';
import { useWideView } from './useWideView';
import {
  documentHref,
  readDocumentQuery,
  toCheckHref,
  writeDocumentQuery,
  type DocumentQuery,
  FROM_LIST,
} from './documentRoute';
import { DocumentTable } from './DocumentTable';
import { DocumentRows } from './DocumentRows';
import { ViewMenu } from './ViewMenu';
import { FillNotices } from './FillNotices';
import { DocumentUpload } from './DocumentUpload';
import { IncomingRows } from './IncomingRows';
import { ToCheckStrip } from './ToCheckStrip';
import { useToCheck } from './useDocumentCounts';
import { useHeld } from './useHeld';
import type { useDocumentUploads } from './useDocumentUploads';
import type { TrashOutcome } from './trashPicked';
import { Button } from '@/components/ui/button';
import { useCapabilities } from '@/admin/useAdmin';
import { useShortcuts } from '@/lib/shortcuts';

/** moveRowFocus moves the focus to the next or previous document's open button: Enter then opens
 * it, as the button's own key. From outside the list, j takes the first and k the last. */
function moveRowFocus(delta: 1 | -1) {
  const rows = Array.from(document.querySelectorAll<HTMLElement>('[data-document-open]'));
  if (rows.length === 0) return;
  const at = rows.findIndex((row) => row === document.activeElement);
  const target = at < 0 ? (delta > 0 ? 0 : rows.length - 1) : at + delta;
  const row = rows[Math.min(Math.max(target, 0), rows.length - 1)];
  row?.focus();
  row?.scrollIntoView({ block: 'nearest' });
}

/** Where the person was in a list when they opened a paper from it. */
export interface ListPlace {
  readonly href: string;
  readonly top: number;
}

export default function DocumentsWorkspace({
  uploads,
  placeRef,
  onAskAura,
  onTrashed,
}: {
  readonly uploads: ReturnType<typeof useDocumentUploads>;
  readonly placeRef: RefObject<ListPlace | null>;
  /** Writes a question in the main chat, unsent. */
  readonly onAskAura: (question: string) => void;
  readonly onTrashed: (outcome: TrashOutcome) => void;
}) {
  const { t } = useTranslation();
  const { identityId } = useCapabilities();
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  const query = useMemo(() => {
    const state = readDocumentQuery(search);
    return { ...state, filter: { ...state.filter, inbox: pathname === '/documents/inbox' } };
  }, [pathname, search]);
  const { filter, page: request, display } = query;
  const changeQuery = useCallback(
    (next: DocumentQuery, replace = false) => {
      void navigate(`${pathname}?${writeDocumentQuery(next)}`, { replace });
    },
    [navigate, pathname],
  );
  const changeFilter = (next: DocumentsFilter) => {
    // While a search is typed each letter takes the place of the one before, so that one Back
    // leaves the search.
    const onlySearch =
      JSON.stringify({ ...next, search: '' }) === JSON.stringify({ ...filter, search: '' });
    const typing = onlySearch && filter.search !== '' && next.search !== filter.search;
    changeQuery({ ...query, filter: next, page: { ...request, offset: 0 } }, typing);
  };
  const [shownFields, setShownFields] = useState(readShownFields);
  const { lists, names, customFields } = useDocumentLists();
  const wide = useWideView();
  const page = useLibraryPage(filter, request);
  const { rows, total, facets } = page;
  // A page past the end is empty too, and there the search did find.
  const notFound = total === 0 ? filter.search.trim() : '';
  const searchOnly = notFound !== '' && !isNarrowed(filter);
  const recount = page.recount;
  const bulk = useBulkEdit({ rows, total, filter, facets, recount, onTrashed });
  const { selecting, startSelecting, stopSelecting } = bulk;
  // The list as it opens: no filter and no search, so the papers to check stand over it.
  const home = !isNarrowed(filter) && filter.search.trim() === '';
  const scroller = useRef<HTMLDivElement>(null);
  const below = useRef<HTMLDivElement>(null);
  const toCheck = useToCheck(identityId, home);
  // A stale answer is from before a change, a paper just confirmed among them.
  const waiting = useHeld(toCheck.isStale ? undefined : toCheck.data, below);
  const placing = home && !waiting.decided && !toCheck.isError;
  const here = `${filter.inbox ? 'inbox' : 'library'}?${writeDocumentQuery(query)}`;
  const leave = (to: string, state?: typeof FROM_LIST) => {
    placeRef.current = { href: here, top: scroller.current?.scrollTop ?? 0 };
    void navigate(to, { state });
  };
  const openPaper = (id: string) => {
    leave(documentHref(id, pathname, query), FROM_LIST);
  };
  // Back from a paper, the list is where it was left.
  useLayoutEffect(() => {
    if (page.isPending || placing || placeRef.current?.href !== here) return;
    if (scroller.current) scroller.current.scrollTop = placeRef.current.top;
    placeRef.current = null;
  });
  // While selecting, the table's name picks the document instead of leaving for it.
  const open = (id: string) => {
    if (!selecting) {
      openPaper(id);
      return;
    }
    const row = rows.find((item) => item.id === id);
    if (row) bulk.selectionApi.toggle(row);
  };
  // The toolbar and the selection bar take each other's place, with the control that had the focus:
  // it goes to the cross of the one, and back to the more button of the other.
  const wasSelecting = useRef(selecting);
  useEffect(() => {
    if (wasSelecting.current === selecting) return;
    wasSelecting.current = selecting;
    const next = selecting ? '[data-leave-selection]' : '[data-more]';
    document.querySelector<HTMLElement>(next)?.focus();
  }, [selecting]);
  useShortcuts('documents.list', {
    search: () => document.querySelector<HTMLElement>('[data-document-search]')?.focus(),
    next: () => {
      moveRowFocus(1);
    },
    previous: () => {
      moveRowFocus(-1);
    },
    ...(selecting ? { leave: stopSelecting } : {}),
  });
  const sort = (value: string) => {
    changeQuery({ ...query, page: { ...request, sort: value, offset: 0 } });
  };
  const turnTo = (offset: number) => {
    changeQuery({ ...query, page: { ...request, offset } });
  };
  // Papers moved away can leave the list on a page that is no longer there.
  const pastEnd = !page.isPending && !page.isError && request.offset > 0 && request.offset >= total;
  const lastOffset = Math.max(0, Math.floor((total - 1) / request.limit) * request.limit);
  useEffect(() => {
    if (pastEnd) changeQuery({ ...query, page: { ...request, offset: lastOffset } }, true);
  }, [pastEnd, lastOffset, changeQuery, query, request]);
  const table = wide && display === 'table';
  const allChecked =
    filter.inbox &&
    total === 0 &&
    filter.search.trim() === '' &&
    !isNarrowed({ ...filter, inbox: false });
  const emptyLibrary = home && !page.isPending && !page.isError && total === 0;
  const nothingYet = emptyLibrary && uploads.items.length === 0;
  const upload = <DocumentUpload onFiles={uploads.add} />;

  return (
    <section
      aria-label={t('documents.title')}
      className="flex h-full min-h-0 min-w-0 flex-col bg-bg"
    >
      <div className="shrink-0">
        {/* While selecting, the selection bar takes the whole toolbar's place, as Paperless's
            bulk editor does: two rows of the same names were easy to confuse. */}
        {selecting ? (
          <BulkBar {...bulk.bar} lists={lists} customFields={customFields} />
        ) : (
          <FilterBar
            upload={nothingYet ? null : <DocumentUpload onFiles={uploads.add} round />}
            filter={filter}
            onChange={changeFilter}
            facets={facets}
            lists={lists}
            names={names}
            customFields={customFields}
          >
            {wide && (
              <div
                className="flex shrink-0 gap-1"
                role="group"
                aria-label={t('documents.workspace.display')}
              >
                {(['cards', 'table'] as const).map((mode) => {
                  const Icon = mode === 'cards' ? LayoutGrid : List;
                  return (
                    <Button
                      key={mode}
                      size="icon"
                      variant={display === mode ? 'secondary' : 'ghost'}
                      aria-pressed={display === mode}
                      aria-label={t(`documents.workspace.${mode}`)}
                      title={t(`documents.workspace.${mode}`)}
                      onClick={() => {
                        saveDisplay(mode);
                        changeQuery({ ...query, display: mode });
                      }}
                    >
                      <Icon aria-hidden="true" />
                    </Button>
                  );
                })}
              </div>
            )}
            <ViewMenu
              identity={identityId}
              query={query}
              onSort={sort}
              onFilterChange={changeFilter}
              customFields={customFields}
              shownFields={shownFields}
              onShownFieldsChange={(ids) => {
                setShownFields(ids);
                saveShownFields(ids);
              }}
              columns={table}
              onSelect={startSelecting}
            />
          </FilterBar>
        )}
      </div>
      <BulkConfirmDialog {...bulk.confirm} names={names} customFields={customFields} />
      <TrashConfirmDialog {...bulk.trashAsk} />
      <div
        ref={scroller}
        data-page-scroll
        className="flex min-h-0 flex-1 flex-col overflow-y-auto [scrollbar-gutter:stable]"
      >
        <FillNotices />
        {!selecting && (
          <IncomingRows
            uploads={uploads}
            names={names}
            onOpen={(id, key) => {
              uploads.dismiss(key);
              openPaper(id);
            }}
          />
        )}
        <div ref={below} className="flex shrink-0 grow flex-col">
          {!selecting && home && (
            <ToCheckStrip
              waiting={waiting.value}
              names={names}
              phone={!wide}
              onOpen={(id) => {
                leave(toCheckHref(id, display));
              }}
            />
          )}
          {!selecting && !emptyLibrary && (
            <header className="flex shrink-0 flex-wrap items-baseline gap-2 px-3 py-2">
              <PageHeading className="font-display text-xl font-semibold">
                {t(`documents.workspace.${filter.inbox ? 'inbox' : 'library'}`)}
              </PageHeading>
              {/* While the counts are missing the total is 0 and pending: no false zero is shown. */}
              {(!page.isPending || total > 0) && (
                <span className="text-xs text-text-muted">
                  {t('documents.total', { count: total })}
                </span>
              )}
            </header>
          )}
          {page.isError ? (
            <div role="alert" className="p-5 text-danger">
              {t('documents.loadFailed')}{' '}
              <Button
                variant="outline"
                onClick={() => {
                  // A failed recount leaves this alert in place.
                  page.recount().catch(() => undefined);
                }}
              >
                {t('documents.workspace.retry')}
              </Button>
            </div>
          ) : page.isPending ? (
            <p role="status" className="p-5 text-text-muted">
              {t('documents.loading')}
            </p>
          ) : emptyLibrary ? (
            nothingYet && (
              <div className="grid flex-1 place-content-center justify-items-center gap-3 p-6 text-center">
                <p className="text-sm text-text-muted">{t('documents.workspace.emptyLibrary')}</p>
                {upload}
              </div>
            )
          ) : allChecked ? (
            <div className="grid flex-1 place-content-center justify-items-center gap-3 p-6 text-center">
              <h2 className="font-display text-xl">{t('documents.workspace.allChecked')}</h2>
              <Button
                variant="outline"
                className="min-h-[44px]"
                onClick={() => {
                  void navigate('/documents/library');
                }}
              >
                {t('documents.workspace.library')}
              </Button>
            </div>
          ) : rows.length === 0 && total > 0 ? (
            // The server still answers this page with what was just moved: the rest is coming.
            <p role="status" className="p-5 text-text-muted">
              {t('documents.workspace.pageMoved')}
            </p>
          ) : rows.length === 0 ? (
            <div className="grid flex-1 place-content-center gap-3 p-6 text-center">
              <h2 className="line-clamp-4 font-display text-xl wrap-anywhere">
                {notFound === ''
                  ? t('documents.workspace.empty')
                  : t(
                      `documents.workspace.${isNarrowed(filter) ? 'noneFoundFiltered' : 'noneFound'}`,
                      {
                        search: notFound,
                      },
                    )}
              </h2>
              <p className="text-sm text-text-muted">
                {t(`documents.workspace.${searchOnly ? 'searchHint' : 'emptyHint'}`)}
              </p>
              {notFound !== '' && (
                <Button
                  className="min-h-[44px]"
                  onClick={() => {
                    onAskAura(t('documents.workspace.askAuraQuestion', { search: notFound }));
                  }}
                >
                  {t('documents.workspace.askAura')}
                </Button>
              )}
              <Button
                variant="outline"
                onClick={() => {
                  changeFilter({ ...EMPTY_FILTER, inbox: filter.inbox });
                }}
              >
                {t(`documents.workspace.${searchOnly ? 'clearSearch' : 'clear'}`)}
              </Button>
            </div>
          ) : table ? (
            <DocumentTable
              rows={rows}
              names={names}
              customFields={customFields}
              shownFields={shownFields}
              selection={bulk.selectionApi}
              selecting={selecting}
              sort={request.sort}
              onSort={sort}
              onOpen={open}
              onFilter={(field, id) => {
                changeFilter(withField(filter, 'include', field, id));
              }}
            />
          ) : (
            <DocumentRows
              rows={rows}
              names={names}
              shape={wide ? 'card' : 'row'}
              selection={bulk.selectionApi}
              selecting={selecting}
              onOpen={open}
            />
          )}
        </div>
      </div>
      {total > 0 && (
        <footer className="mt-auto flex shrink-0 items-center justify-center gap-2 border-t border-border px-3 py-1">
          <Button
            size="icon"
            variant="ghost"
            aria-label={t('documents.workspace.previous')}
            disabled={request.offset === 0 || page.isPending}
            onClick={() => {
              turnTo(Math.max(0, request.offset - request.limit));
            }}
          >
            <ChevronLeft aria-hidden="true" />
          </Button>
          <span className="text-xs whitespace-nowrap text-text-muted tabular-nums">
            {t('documents.workspace.page', {
              from: Math.min(request.offset + 1, total),
              to: Math.min(request.offset + request.limit, total),
              total,
            })}
          </span>
          <Button
            size="icon"
            variant="ghost"
            aria-label={t('documents.workspace.next')}
            disabled={request.offset + request.limit >= total || page.isPending}
            onClick={() => {
              turnTo(request.offset + request.limit);
            }}
          >
            <ChevronRight aria-hidden="true" />
          </Button>
        </footer>
      )}
    </section>
  );
}
