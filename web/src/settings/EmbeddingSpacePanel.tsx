import { useId, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  EMBEDDING_SPACE_QUERY_KEY,
  fetchEmbeddingSpace,
  type FamilyState,
  type TenantSpaceReport,
} from './embeddingSpaceApi';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';

const COUNTS = [
  ['in_space', 'inSpace', ''],
  ['other_space', 'otherSpace', 'text-warning'],
  ['no_vector', 'noVector', ''],
  ['rejected', 'rejected', 'text-danger'],
] as const;

function FamilyRows({ family }: { readonly family: FamilyState }) {
  const { t, i18n } = useTranslation();
  const number = (value: number) => value.toLocaleString(i18n.language);
  const headingId = `embedding-family-${family.family}-${family.space}`;
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <h5 id={headingId} className="text-[0.9rem] font-semibold text-text">
          {t(`embeddingRoute.space.families.${family.family}`, { defaultValue: family.family })}
        </h5>
        <Badge variant={family.open ? 'success' : 'warning'}>
          {t(family.open ? 'embeddingRoute.space.dense' : 'embeddingRoute.space.lexical')}
        </Badge>
      </div>
      <ul aria-labelledby={headingId} className="flex flex-col text-[0.9rem]">
        {family.types.map((tally) => (
          <li key={tally.type} className="flex flex-col border-t border-border py-1">
            <span className="text-text">
              {t(`embeddingRoute.space.types.${tally.type}`, { defaultValue: tally.type })}
            </span>
            <dl className="flex flex-wrap gap-x-3 tabular-nums">
              {COUNTS.map(([count, column, tone]) => (
                <div key={count} className="flex gap-1">
                  <dt className="text-text-faint">{t(`embeddingRoute.space.columns.${column}`)}</dt>
                  <dd className={tally[count] > 0 && tone !== '' ? tone : 'text-text'}>
                    {number(tally[count])}
                  </dd>
                </div>
              ))}
            </dl>
          </li>
        ))}
      </ul>
    </div>
  );
}

function TenantReport({ report }: { readonly report: TenantSpaceReport }) {
  const { t } = useTranslation();
  return (
    <article className="flex flex-col gap-3 rounded-md border border-border bg-surface p-3">
      <h4 className="font-mono text-[0.85rem] wrap-anywhere text-text-faint">
        {t('embeddingRoute.space.tenant', { id: report.identity_id })}
      </h4>
      {report.families.map((family) => (
        <FamilyRows key={family.family} family={family} />
      ))}
      {report.stuck_documents.length > 0 ? (
        <div className="flex flex-col gap-1 text-[0.9rem]">
          <p className="font-semibold text-text">{t('embeddingRoute.space.stuck')}</p>
          <ul className="flex flex-col gap-0.5">
            {report.stuck_documents.map((doc) => (
              <li key={doc.source_key} className="break-all text-text-muted">
                {doc.file_name}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {report.ingest_errors > 0 ? (
        <p className="text-[0.9rem] text-danger">
          {t('embeddingRoute.space.ingestErrors', { count: report.ingest_errors })}
        </p>
      ) : null}
    </article>
  );
}

// needsALook is true when the report asks the operator to act: a keyword-only family, a refused
// text, a document stuck in another space or an ingest error.
function needsALook(tenants: readonly TenantSpaceReport[]): boolean {
  return tenants.some(
    (report) =>
      report.stuck_documents.length > 0 ||
      report.ingest_errors > 0 ||
      report.families.some(
        (family) => !family.open || family.types.some((tally) => tally.rejected > 0),
      ),
  );
}

function SpaceGate({ tenants }: { readonly tenants: readonly TenantSpaceReport[] }) {
  const { t } = useTranslation();
  if (tenants.length === 0) {
    return null;
  }
  const lexical = tenants.reduce(
    (count, report) => count + report.families.filter((family) => !family.open).length,
    0,
  );
  return lexical === 0 ? (
    <Badge variant="success">{t('embeddingRoute.space.dense')}</Badge>
  ) : (
    <Badge variant="warning">{t('embeddingRoute.space.lexicalFamilies', { count: lexical })}</Badge>
  );
}

// EmbeddingSpacePanel shows, per identity and family, where every stored vector stands against
// the space Aura reads in (spec §10): a family with any vector elsewhere is keyword-only until
// it is re-embedded, and a document that will not re-index is named here. The lists run to a
// screen per identity, so the panel stays closed while the report needs no look; the gate in
// its header says the rest.
export function EmbeddingSpacePanel() {
  const { t } = useTranslation();
  const query = useQuery({ queryKey: EMBEDDING_SPACE_QUERY_KEY, queryFn: fetchEmbeddingSpace });
  // null until the operator clicks: from then on their choice holds over the report's.
  const [toggled, setToggled] = useState<boolean | null>(null);
  const bodyId = useId();
  const spaceError = query.data?.space_error ?? '';
  const tenants = query.data?.tenants ?? [];
  const open = toggled ?? (query.isError || spaceError !== '' || needsALook(tenants));

  let body;
  if (query.isPending) {
    body = (
      <p role="status" className="text-[0.9rem] text-text-muted">
        {t('embeddingRoute.space.loading')}
      </p>
    );
  } else if (query.isError) {
    body = (
      <p role="alert" className="text-[0.9rem] text-danger">
        {t('embeddingRoute.space.error')}
      </p>
    );
  } else if (spaceError !== '') {
    body = (
      <p role="alert" className="text-[0.9rem] text-danger">
        {t('embeddingRoute.space.spaceError', { message: spaceError })}
      </p>
    );
  } else {
    body = (
      <>
        <p className="text-[0.9rem] text-text">
          <span className="text-text-faint">{t('embeddingRoute.space.current')}: </span>
          <span className="font-mono text-[0.85rem] wrap-anywhere">{query.data.space}</span> ·{' '}
          {query.data.space_label}
        </p>
        {query.data.floors_calibrated ? null : (
          <p className="text-[0.9rem] text-warning">{t('embeddingRoute.space.uncalibrated')}</p>
        )}
        {tenants.length === 0 ? (
          <p className="text-[0.9rem] text-text-muted">{t('embeddingRoute.space.noTenants')}</p>
        ) : (
          tenants.map((report) => <TenantReport key={report.identity_id} report={report} />)
        )}
      </>
    );
  }

  return (
    <section aria-labelledby="embedding-space-heading" className="flex flex-col gap-3 px-4 py-3">
      <h3 id="embedding-space-heading">
        <Button
          type="button"
          variant="ghost"
          aria-expanded={open}
          aria-controls={bodyId}
          onClick={() => {
            setToggled(!open);
          }}
          className="-mx-2 h-auto min-h-[44px] w-[calc(100%+1rem)] flex-wrap justify-between gap-2 px-2 py-1.5 text-[0.95rem] font-medium whitespace-normal text-text"
        >
          <span className="flex items-center gap-2">
            {open ? <ChevronDown aria-hidden="true" /> : <ChevronRight aria-hidden="true" />}
            {t('embeddingRoute.space.heading')}
          </span>
          {query.isSuccess && spaceError === '' ? <SpaceGate tenants={tenants} /> : null}
        </Button>
      </h3>
      <div id={bodyId} hidden={!open} className="flex flex-col gap-3">
        {open ? (
          <>
            <p className="max-w-2xl text-[0.9rem] leading-relaxed text-text-muted">
              {t('embeddingRoute.space.body')}
            </p>
            {body}
          </>
        ) : null}
      </div>
    </section>
  );
}
