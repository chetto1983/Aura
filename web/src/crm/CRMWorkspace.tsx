import { useEffect, useState, type ReactNode } from 'react';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { Search } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { fetchAllOpportunities, fetchCRMList, fetchCRMSchema, type CRMEntity } from './crmApi';
import { crmErrorText } from './crmModel';
import { CRMPipeline } from './CRMPipeline';
import { CRMRecordPanel } from './CRMRecordPanel';
import { CRMTable } from './CRMTable';
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group';
import { Input } from '@/components/ui/input';
import './crm.css';

const ENTITIES = ['people', 'companies', 'opportunities'] as const satisfies readonly CRMEntity[];
const SEARCH_DELAY_MS = 250;

type DealsView = 'pipeline' | 'list';

/**
 * The team CRM in the cockpit: Relaticle's contacts, companies and deals, read through
 * /api/crm as the signed-in person. A list per entity (SVAR Grid), the deals by stage (SVAR
 * Kanban), and the record beside either.
 */
export default function CRMWorkspace({ mobileMenu }: { readonly mobileMenu?: ReactNode }) {
  const { t } = useTranslation();
  const [entity, setEntity] = useState<CRMEntity>('people');
  const [dealsView, setDealsView] = useState<DealsView>('pipeline');
  const [search, setSearch] = useState('');
  const [q, setQ] = useState('');
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState<string | null>(null);

  useEffect(() => {
    const timer = setTimeout(() => {
      setQ(search);
      setPage(1);
    }, SEARCH_DELAY_MS);
    return () => {
      clearTimeout(timer);
    };
  }, [search]);

  const pipeline = entity === 'opportunities' && dealsView === 'pipeline';
  const list = useQuery({
    queryKey: ['crm', entity, 'list', page, q],
    queryFn: () => fetchCRMList(entity, { page, q }),
    placeholderData: keepPreviousData,
    retry: false,
    enabled: !pipeline,
  });
  const deals = useQuery({
    queryKey: ['crm', 'opportunities', 'all'],
    queryFn: fetchAllOpportunities,
    retry: false,
    enabled: pipeline,
  });
  const schema = useQuery({
    queryKey: ['crm', entity, 'schema'],
    queryFn: () => fetchCRMSchema(entity),
    staleTime: Infinity,
    retry: false,
  });
  const stages = schema.data?.custom_fields.stage?.options ?? [];
  const failed = pipeline ? deals.error : list.error;

  function selectEntity(next: CRMEntity) {
    setEntity(next);
    setSelected(null);
    setSearch('');
    setQ('');
    setPage(1);
  }

  return (
    <section aria-label={t('crm.title')} className="flex h-full min-h-0 min-w-0 flex-col bg-bg">
      <header className="flex flex-wrap items-center gap-3 border-b border-border px-3 py-2">
        {mobileMenu}
        <h1 className="text-base font-semibold text-text">{t('crm.title')}</h1>
        <nav aria-label={t('crm.title')} className="flex items-center gap-1">
          {ENTITIES.map((item) => (
            <button
              key={item}
              type="button"
              aria-current={item === entity ? 'page' : undefined}
              className="aura-crm-tab rounded-md px-3 py-1.5 text-sm text-text-muted"
              onClick={() => {
                selectEntity(item);
              }}
            >
              {t(`crm.tabs.${item}`)}
            </button>
          ))}
        </nav>
        <div className="ml-auto flex items-center gap-2">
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
          {!pipeline && (
            <label className="relative">
              <span className="sr-only">{t('crm.search')}</span>
              <Search
                aria-hidden="true"
                className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-text-muted"
              />
              <Input
                type="search"
                value={search}
                placeholder={t('crm.search')}
                className="h-8 w-56 pl-8"
                onChange={(event) => {
                  setSearch(event.target.value);
                }}
              />
            </label>
          )}
        </div>
      </header>
      {failed !== null && (
        <p role="alert" className="px-3 py-2 text-sm text-danger">
          {crmErrorText(failed, t)}
        </p>
      )}
      {pipeline && deals.data?.truncated === true && (
        <p role="status" className="px-3 py-2 text-sm text-text-muted">
          {t('crm.pipeline.truncated', { count: deals.data.items.length })}
        </p>
      )}
      <div className="flex min-h-0 min-w-0 flex-1">
        {pipeline ? (
          deals.data !== undefined ? (
            <CRMPipeline stages={stages} deals={deals.data.items} onOpen={setSelected} />
          ) : (
            <Loading pending={deals.isPending} />
          )
        ) : list.data !== undefined ? (
          list.data.total === 0 ? (
            <p role="status" className="grid flex-1 place-items-center text-sm text-text-muted">
              {q === '' ? t('crm.empty') : t('crm.noMatch', { q })}
            </p>
          ) : (
            <CRMTable
              entity={entity}
              page={list.data}
              selectedId={selected}
              onOpen={setSelected}
              onPage={setPage}
            />
          )
        ) : (
          <Loading pending={list.isPending} />
        )}
        {selected !== null && (
          <CRMRecordPanel
            entity={entity}
            id={selected}
            schema={schema.data}
            onClose={() => {
              setSelected(null);
            }}
          />
        )}
      </div>
    </section>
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
