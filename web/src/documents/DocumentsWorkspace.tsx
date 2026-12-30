import { useCallback, useMemo, useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useLocation, useNavigate } from 'react-router';
import { useTranslation } from 'react-i18next';
import { PageHeading } from '../shell/PageHeading';
import { EMPTY_FILTER, fetchTotal, withField, type DocumentsFilter } from './documentsApi';
import { BulkBar } from './BulkBar';
import { BulkConfirmDialog } from './BulkConfirmDialog';
import { FilterBar } from './FilterBar';
import { useBulkEdit } from './useBulkEdit';
import { readShownFields, saveShownFields } from './documentsPrefs';
import { useDocumentLists } from './useDocumentLists';
import { useLibraryPage } from './useLibraryPage';
import { useWideView } from './useWideView';
import {
  documentHref,
  readDocumentQuery,
  writeDocumentQuery,
  type DocumentQuery,
} from './documentRoute';
import { DocumentTable } from './DocumentTable';
import { DocumentCards } from './DocumentCards';
import { FillNotices } from './FillNotices';
import { SaveViewButton } from './SavedViews';
import { Select } from '@/components/ui/select';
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

export default function DocumentsWorkspace({
  upload,
  onAskAura,
}: {
  readonly upload?: ReactNode;
  /** Writes a question in the main chat, unsent. */
  readonly onAskAura: (question: string) => void;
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
    (next: DocumentQuery) => {
      void navigate(`${pathname}?${writeDocumentQuery(next)}`);
    },
    [navigate, pathname],
  );
  const changeFilter = (next: DocumentsFilter) => {
    changeQuery({ ...query, filter: next, page: { ...request, offset: 0 } });
  };
  const [shownFields, setShownFields] = useState(readShownFields);
  const { lists, names, customFields } = useDocumentLists();
  const wide = useWideView();
  const page = useLibraryPage(filter, request);
  const count = useQuery({
    queryKey: ['documents', identityId, 'suggestions', filter.fileType],
    queryFn: ({ signal }) =>
      fetchTotal({ ...EMPTY_FILTER, fileType: filter.fileType, needsReview: true }, signal),
    enabled: !!identityId,
  });
  const { rows, total, facets } = page;
  // A page past the end is empty too, and there the search did find.
  const notFound = total === 0 ? filter.search.trim() : '';
  const bulk = useBulkEdit({ rows, total, filter, facets, recount: page.recount });
  const open = (id: string) => {
    void navigate(documentHref(id, pathname, query));
  };
  useShortcuts('documents.list', {
    search: () => document.querySelector<HTMLElement>('[data-document-search]')?.focus(),
    next: () => {
      moveRowFocus(1);
    },
    previous: () => {
      moveRowFocus(-1);
    },
  });
  const sortKey = request.sort.replace(/^-/, '');
  const descending = request.sort.startsWith('-');
  const sort = (value: string) => {
    changeQuery({ ...query, page: { ...request, sort: value, offset: 0 } });
  };
  const controls = (
    <div className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2">
      <Button
        size="sm"
        variant={filter.needsReview ? 'default' : 'outline'}
        aria-pressed={filter.needsReview}
        onClick={() => {
          changeFilter({ ...filter, needsReview: !filter.needsReview });
        }}
      >
        {t('documents.workspace.suggestions')} <span className="ml-1">{count.data ?? '—'}</span>
      </Button>
      <Button
        size="sm"
        variant={filter.duplicates ? 'default' : 'outline'}
        aria-pressed={filter.duplicates}
        onClick={() => {
          changeFilter({ ...filter, duplicates: !filter.duplicates });
        }}
      >
        {t('documents.workspace.duplicates')}
      </Button>
      <Select
        size="sm"
        className="min-h-[44px] w-auto md:min-h-8"
        aria-label={t('documents.workspace.sort')}
        value={sortKey}
        options={['indexed_at', 'document_date', 'file_name'].map((value) => ({
          value,
          label: t(`documents.workspace.${value}`),
        }))}
        onValueChange={(value) => {
          sort(`${descending ? '-' : ''}${value}`);
        }}
      />
      <Button
        size="sm"
        variant="ghost"
        aria-label={t('documents.workspace.direction')}
        onClick={() => {
          sort(`${descending ? '' : '-'}${sortKey}`);
        }}
      >
        {t(`documents.workspace.${descending ? 'descending' : 'ascending'}`)}
      </Button>
      <Select
        size="sm"
        className="min-h-[44px] w-auto md:min-h-8"
        aria-label={t('documents.workspace.pageSize')}
        value={String(request.limit)}
        options={[25, 50, 100].map((value) => ({ value: String(value), label: String(value) }))}
        onValueChange={(value) => {
          changeQuery({ ...query, page: { ...request, limit: Number(value), offset: 0 } });
        }}
      />
      <div
        className="ml-auto flex gap-1"
        role="group"
        aria-label={t('documents.workspace.display')}
      >
        {(['table', 'compact', 'cards'] as const).map((mode) => (
          <Button
            key={mode}
            size="sm"
            variant={display === mode ? 'secondary' : 'ghost'}
            aria-pressed={display === mode}
            onClick={() => {
              changeQuery({ ...query, display: mode });
            }}
          >
            {t(`documents.workspace.${mode}`)}
          </Button>
        ))}
      </div>
    </div>
  );

  return (
    <section
      aria-label={t('documents.title')}
      className="flex h-full min-h-0 min-w-0 flex-col bg-bg"
    >
      <header className="flex flex-wrap items-center gap-3 border-b border-border px-4 py-3">
        <div className="mr-auto">
          <PageHeading className="font-display text-xl font-semibold">
            {t(`documents.workspace.${filter.inbox ? 'inbox' : 'library'}`)}
          </PageHeading>
          {/* While the counts are missing the total is 0 and pending: no false zero is shown. */}
          {(!page.isPending || total > 0) && (
            <span className="text-xs text-text-muted">
              {t('documents.total', { count: total })}
            </span>
          )}
        </div>
        {upload}
        <SaveViewButton identity={identityId} query={query} />
      </header>
      <div className="shrink-0">
        <FillNotices />
        {bulk.active ? (
          <BulkBar {...bulk.bar} lists={lists} customFields={customFields} />
        ) : (
          <FilterBar
            compact={!wide}
            children={!wide ? controls : undefined}
            filter={filter}
            onChange={changeFilter}
            facets={facets}
            lists={lists}
            names={names}
            customFields={customFields}
            shownFields={shownFields}
            onShownFieldsChange={(ids) => {
              setShownFields(ids);
              saveShownFields(ids);
            }}
          />
        )}
        {wide && controls}
      </div>
      <BulkConfirmDialog {...bulk.confirm} names={names} customFields={customFields} />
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
      ) : rows.length === 0 ? (
        <div className="grid flex-1 place-content-center gap-3 p-6 text-center">
          <h2 className="line-clamp-4 font-display text-xl wrap-anywhere">
            {notFound === ''
              ? t('documents.workspace.empty')
              : t('documents.workspace.noneFound', { search: notFound })}
          </h2>
          <p className="text-sm text-text-muted">{t('documents.workspace.emptyHint')}</p>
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
            {t('documents.workspace.clear')}
          </Button>
        </div>
      ) : display === 'table' && wide ? (
        <DocumentTable
          rows={rows}
          names={names}
          customFields={customFields}
          shownFields={shownFields}
          selection={bulk.selectionApi}
          sort={request.sort}
          onSort={sort}
          onOpen={open}
          onFilter={(field, id) => {
            changeFilter(withField(filter, 'include', field, id));
          }}
        />
      ) : (
        <DocumentCards
          rows={rows}
          names={names}
          cards={display === 'cards'}
          selection={bulk.selectionApi}
          onOpen={open}
        />
      )}
      {total > 0 && (
        <footer className="mt-auto flex shrink-0 items-center justify-between gap-2 border-t border-border px-3 py-2">
          <Button
            size="sm"
            variant="outline"
            disabled={request.offset === 0 || page.isPending}
            onClick={() => {
              changeQuery({
                ...query,
                page: { ...request, offset: Math.max(0, request.offset - request.limit) },
              });
            }}
          >
            {t('documents.workspace.previous')}
          </Button>
          <span className="text-xs text-text-muted">
            {t('documents.workspace.page', {
              from: Math.min(request.offset + 1, total),
              to: Math.min(request.offset + request.limit, total),
              total,
            })}
          </span>
          <Button
            size="sm"
            variant="outline"
            disabled={request.offset + request.limit >= total || page.isPending}
            onClick={() => {
              changeQuery({
                ...query,
                page: { ...request, offset: request.offset + request.limit },
              });
            }}
          >
            {t('documents.workspace.next')}
          </Button>
        </footer>
      )}
    </section>
  );
}
