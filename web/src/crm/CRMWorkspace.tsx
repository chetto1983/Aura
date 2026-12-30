import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { ListFilter, Plus, Search } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  accountQuery,
  fetchCRMList,
  fetchCRMSchema,
  type CRMEntity,
  type CRMFilter,
} from './crmApi';
import { CRMExportButton } from './CRMExportButton';
import { CRMAddressBookDialog } from './import/CRMAddressBookDialog';
import { CRMImportDialog } from './import/CRMImportDialog';
import { IMPORTABLE } from './import/csvImport';
import { CRMFilterSidebar } from './CRMFilterSidebar';
import {
  choiceFields,
  hasFilters,
  listFilter,
  NO_FILTERS,
  SORTS,
  toggleFields,
  type CRMListFilters,
} from './crmFilters';
import { crmErrorText } from './crmModel';
import { CRMPipeline } from './CRMPipeline';
import { CRMRecordPanel } from './CRMRecordPanel';
import { CRMTable } from './CRMTable';
import { CRMBulkBar } from './CRMBulkBar';
import type { Picked } from './pickContext';
import { CRMGlobalSearch } from './CRMGlobalSearch';
import { CRMMyTasks } from './CRMMyTasks';
import { CRMOverview } from './CRMOverview';
import { CRMFieldSettings } from './settings/CRMFieldSettings';
import { CRMStageSettings } from './settings/CRMStageSettings';
import { SEARCH_DELAY_MS } from './useSettled';
import { ToolLabel } from './ToolLabel';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { usePhoneShell } from '@/shell/breakpoints';
import { Select } from '@/components/ui/select';
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group';
import './crm.css';

/** Relaticle's source, which AGPLv3 §13 asks the cockpit to offer beside the CRM it serves: the
 * upstream release docker/aura-crm's FROM pins, and the overlay Aura builds on it.
 * CRMWorkspace.test.tsx fails when RELATICLE_VERSION and the pin part. */
const RELATICLE_VERSION = '3.17.0';
const UPSTREAM_SOURCE = `https://github.com/relaticle/relaticle/tree/v${RELATICLE_VERSION}`;
const OVERLAY_SOURCE = 'https://github.com/chetto1983/aura/tree/master/docker/aura-crm';

const ENTITIES = ['people', 'companies', 'opportunities'] as const satisfies readonly CRMEntity[];
const NEW = '\u0000new';

type DealsView = 'pipeline' | 'list';
type Board = 'overview' | 'mine';

/**
 * The team CRM in the cockpit: Relaticle's contacts, companies and deals, read through
 * /api/crm as the signed-in person. A list per entity (SVAR Grid), the deals by stage (SVAR
 * Kanban), and the record beside either.
 */
export default function CRMWorkspace() {
  const { t } = useTranslation();
  // The phone's bar holds the page's title.
  const phone = usePhoneShell();
  const [entity, setEntity] = useState<CRMEntity>('people');
  // A view in place of the entity's list: the overview, where the CRM opens, or "Le mie
  // attività". What it opens shows in that entity's list.
  const [board, setBoard] = useState<Board | null>('overview');
  const [dealsView, setDealsView] = useState<DealsView>('pipeline');
  const [search, setSearch] = useState('');
  const [q, setQ] = useState('');
  const [page, setPage] = useState(1);
  const [sort, setSort] = useState(SORTS.people[0] ?? '');
  // The filters chosen, and the filter they make: its date bounds are taken when the choice is
  // made, so a list stays one cached query.
  const [filters, setFilters] = useState<{ chosen: CRMListFilters; filter: CRMFilter | null }>({
    chosen: NO_FILTERS,
    filter: null,
  });
  const { filter } = filters;
  // A record's id, NEW for the form of a new one, null for none.
  const [selected, setSelected] = useState<string | null>(null);
  // The records picked for a bulk action. A new search, filter or tab drops them: an action must
  // not reach records the list no longer shows.
  const [picked, setPicked] = useState<ReadonlyMap<string, string>>(new Map());
  const [filtering, setFiltering] = useState(false);
  const pick = useCallback((records: readonly Picked[], on: boolean) => {
    setPicked((current) => {
      const next = new Map(current);
      for (const record of records) {
        if (on) next.set(record.id, record.name);
        else next.delete(record.id);
      }
      return next;
    });
  }, []);

  useEffect(() => {
    // Nothing new searched, as when the list opens: a reset would drop what was just picked.
    if (search === q) return;
    const timer = setTimeout(() => {
      setQ(search);
      setPage(1);
      setPicked(new Map());
    }, SEARCH_DELAY_MS);
    return () => {
      clearTimeout(timer);
    };
  }, [search, q]);

  const pipeline = entity === 'opportunities' && dealsView === 'pipeline';
  const list = useQuery({
    queryKey: ['crm', entity, 'list', page, q, sort, filter],
    queryFn: () => fetchCRMList(entity, { page, q, sort, filter }),
    placeholderData: keepPreviousData,
    retry: false,
    enabled: !pipeline && board === null,
  });
  const schema = useQuery({
    queryKey: ['crm', entity, 'schema'],
    queryFn: () => fetchCRMSchema(entity),
    staleTime: Infinity,
    retry: false,
  });
  const stages = schema.data?.custom_fields.stage?.options ?? [];
  const toggles = useMemo(() => toggleFields(schema.data), [schema.data]);
  const choices = useMemo(() => choiceFields(schema.data), [schema.data]);
  // "Le mie" asks for the companies the reader owns, by their CRM id.
  const account = useQuery({ ...accountQuery, enabled: entity === 'companies' });
  const me = account.data?.user.id ?? null;
  const tags = useMemo(
    () => choices.filter((field) => field.many).map((field) => field.code),
    [choices],
  );
  // The fields come from the schema in either view: a list without them could not open a form.
  const failed = board !== null ? null : ((pipeline ? null : list.error) ?? schema.error);

  function selectEntity(next: CRMEntity) {
    setBoard(null);
    setEntity(next);
    setSelected(null);
    setSearch('');
    setQ('');
    setPage(1);
    setSort(SORTS[next][0] ?? '');
    setFilters({ chosen: NO_FILTERS, filter: null });
    setPicked(new Map());
    setFiltering(false);
  }

  function showBoard(next: Board) {
    setBoard(next);
    setSelected(null);
  }

  /** Opens a record of any entity: a person's company, a company's people and deals. A deal
   * reached from another tab opens in the list; one saved from the pipeline stays there. */
  function openRecord(target: CRMEntity, id: string) {
    if (target !== entity || board !== null) {
      selectEntity(target);
      if (target === 'opportunities') setDealsView('list');
    }
    setSelected(id);
  }

  return (
    <section aria-label={t('crm.title')} className="flex h-full min-h-0 min-w-0 flex-col bg-bg">
      <header className="flex flex-wrap items-center gap-3 border-b border-border px-3 py-2">
        {phone ? null : <h1 className="text-base font-semibold text-text">{t('crm.title')}</h1>}
        <nav
          aria-label={t('crm.title')}
          className="aura-scroll-fade flex max-w-full items-center gap-1 overflow-x-auto"
        >
          <Tab
            current={board === 'overview'}
            onSelect={() => {
              showBoard('overview');
            }}
          >
            {t('crm.overview.tab')}
          </Tab>
          {ENTITIES.map((item) => (
            <Tab
              key={item}
              current={item === entity && board === null}
              onSelect={() => {
                selectEntity(item);
              }}
            >
              {t(`crm.tabs.${item}`)}
            </Tab>
          ))}
          <Tab
            current={board === 'mine'}
            onSelect={() => {
              showBoard('mine');
            }}
          >
            {t('crm.mine.tab')}
          </Tab>
        </nav>
        <CRMGlobalSearch onOpen={openRecord} />
        {board === null && (
          <div className="flex w-full flex-wrap items-center gap-2 md:ml-auto md:w-auto">
            {!pipeline && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="md:hidden"
                aria-expanded={filtering}
                onClick={() => {
                  setFiltering(!filtering);
                }}
              >
                <ListFilter aria-hidden="true" />
                <ToolLabel>{t('crm.filters.title')}</ToolLabel>
              </Button>
            )}
            {entity === 'opportunities' && (
              <ToggleGroup
                type="single"
                size="sm"
                value={dealsView}
                onValueChange={(value: string) => {
                  if (value === 'pipeline' || value === 'list') setDealsView(value);
                }}
              >
                <ToggleGroupItem value="pipeline">{t('crm.views.pipeline')}</ToggleGroupItem>
                <ToggleGroupItem value="list">{t('crm.views.list')}</ToggleGroupItem>
              </ToggleGroup>
            )}
            <CRMFieldSettings entity={entity} />
            {entity === 'opportunities' && <CRMStageSettings />}
            {!pipeline && (
              <Select
                size="sm"
                aria-label={t('crm.sort.label')}
                className="w-48"
                value={sort}
                onValueChange={(value) => {
                  setSort(value);
                  setPage(1);
                }}
                options={SORTS[entity].map((value) => ({ value, label: t(`crm.sort.${value}`) }))}
              />
            )}
            {!pipeline && (
              <label className="relative min-w-40 flex-1 sm:flex-none">
                <span className="sr-only">{t('crm.search')}</span>
                <Search
                  aria-hidden="true"
                  className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-text-muted"
                />
                <Input
                  type="search"
                  value={search}
                  placeholder={t('crm.search')}
                  className="h-8 w-full pl-8 sm:w-56"
                  onChange={(event) => {
                    setSearch(event.target.value);
                  }}
                />
              </label>
            )}
            {!pipeline && (
              <CRMExportButton
                entity={entity}
                q={q}
                sort={sort}
                filter={filter}
                schema={schema.data}
              />
            )}
            {IMPORTABLE.has(entity) && <CRMImportDialog entity={entity} schema={schema.data} />}
            {entity === 'people' && <CRMAddressBookDialog schema={schema.data} />}
            <Button
              type="button"
              size="sm"
              onClick={() => {
                setSelected(NEW);
              }}
            >
              <Plus aria-hidden="true" />
              <ToolLabel>{t(`crm.form.new.${entity}`)}</ToolLabel>
            </Button>
          </div>
        )}
      </header>
      {failed !== null && (
        <div className="flex items-center gap-2 px-3 py-2">
          <p role="alert" className="text-sm text-danger">
            {crmErrorText(failed, t)}
          </p>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => {
              if (schema.isError) void schema.refetch();
              if (!pipeline && list.isError) void list.refetch();
            }}
          >
            {t('crm.retry')}
          </Button>
        </div>
      )}
      {board === null && !pipeline && picked.size > 0 && (
        <CRMBulkBar
          entity={entity}
          picked={picked}
          stages={stages}
          onClear={() => {
            setPicked(new Map());
          }}
          onDone={(succeeded) => {
            pick(
              succeeded.map((id) => ({ id, name: '' })),
              false,
            );
          }}
        />
      )}
      <div className="relative flex min-h-0 min-w-0 flex-1">
        {board === null && !pipeline && (
          <CRMFilterSidebar
            filters={filters.chosen}
            toggles={toggles}
            choices={choices}
            owned={entity === 'companies' && me !== null}
            open={filtering}
            yields={selected !== null}
            onClose={() => {
              setFiltering(false);
            }}
            onChange={(next) => {
              setFilters({ chosen: next, filter: listFilter(next, new Date(), choices, me) });
              setPicked(new Map());
              setPage(1);
            }}
          />
        )}
        {board === 'overview' ? (
          <CRMOverview
            onEntity={selectEntity}
            onPipeline={() => {
              selectEntity('opportunities');
              setDealsView('pipeline');
            }}
            onMine={() => {
              showBoard('mine');
            }}
          />
        ) : board === 'mine' ? (
          <CRMMyTasks onOpen={openRecord} />
        ) : pipeline ? (
          schema.data !== undefined ? (
            <CRMPipeline stages={stages} onOpen={setSelected} />
          ) : (
            <Loading pending={schema.isPending} />
          )
        ) : list.data !== undefined ? (
          list.data.total === 0 ? (
            <p role="status" className="grid flex-1 place-items-center text-sm text-text-muted">
              {q !== ''
                ? t('crm.noMatch', { q })
                : hasFilters(filters.chosen)
                  ? t('crm.noFilterMatch')
                  : t('crm.empty')}
            </p>
          ) : (
            <CRMTable
              entity={entity}
              page={list.data}
              toggles={toggles}
              tags={tags}
              selectedId={selected === NEW ? null : selected}
              picked={picked}
              onPick={pick}
              onOpen={setSelected}
              onPage={setPage}
            />
          )
        ) : (
          <Loading pending={list.isPending} />
        )}
        {selected !== null && (
          <CRMRecordPanel
            key={`${entity}:${selected}`}
            entity={entity}
            id={selected === NEW ? null : selected}
            schema={schema.data}
            schemaError={schema.error}
            onOpen={openRecord}
            onClose={() => {
              setSelected(null);
            }}
          />
        )}
      </div>
      <footer className="flex justify-end gap-1 border-t border-border px-3 py-1 text-xs text-text-muted">
        <span>{t('crm.source.label')}</span>
        <SourceLink href={UPSTREAM_SOURCE}>
          {t('crm.source.upstream', { version: RELATICLE_VERSION })}
        </SourceLink>
        <span aria-hidden="true">·</span>
        <SourceLink href={OVERLAY_SOURCE}>{t('crm.source.overlay')}</SourceLink>
      </footer>
    </section>
  );
}

function Tab({
  current,
  onSelect,
  children,
}: {
  readonly current: boolean;
  readonly onSelect: () => void;
  readonly children: ReactNode;
}) {
  return (
    <button
      type="button"
      aria-current={current ? 'page' : undefined}
      className="aura-crm-tab shrink-0 rounded-md px-3 py-1.5 text-sm whitespace-nowrap text-text-muted"
      onClick={onSelect}
    >
      {children}
    </button>
  );
}

function SourceLink({ href, children }: { readonly href: string; readonly children: ReactNode }) {
  return (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      className="underline underline-offset-2 hover:text-text"
    >
      {children}
    </a>
  );
}

function Loading({ pending }: { readonly pending: boolean }) {
  const { t } = useTranslation();
  if (!pending) return <div className="flex-1" />;
  return (
    <p role="status" className="grid flex-1 place-items-center text-sm text-text-muted">
      {t('crm.loading')}
    </p>
  );
}
