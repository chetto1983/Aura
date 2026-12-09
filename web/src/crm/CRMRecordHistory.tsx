import { useInfiniteQuery } from '@tanstack/react-query';
import { Bot } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { fetchCRMHistory, type CRMEntity, type CRMHistoryEntry, type CRMSchema } from './crmApi';
import { crmErrorText, historyValue, relativeTime } from './crmModel';
import { Section } from './CRMRecordView';
import { useCRMCurrency } from './useCRMCurrency';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { useNow } from '@/lib/useNow';

/** A record's history, from Relaticle's activity log: who changed it, when, what changed, and
 * "via Aura" for a change Aura's agent made for that person rather than their own click. */
export function CRMRecordHistory({
  entity,
  id,
  schema,
}: {
  readonly entity: CRMEntity;
  readonly id: string;
  /** Names each changed field's type, so an amount or a date reads as in the panel above. */
  readonly schema: CRMSchema | undefined;
}) {
  const { t } = useTranslation();
  const history = useInfiniteQuery({
    queryKey: ['crm', 'history', entity, id],
    queryFn: ({ pageParam }) => fetchCRMHistory(entity, id, pageParam),
    initialPageParam: 1,
    getNextPageParam: (page) => page.next_page ?? undefined,
  });
  const entries = history.data?.pages.flatMap((page) => page.items) ?? [];
  return (
    <Section title={t('crm.history.title')}>
      {history.isError && (
        <p role="alert" className="text-sm text-danger">
          {crmErrorText(history.error, t)}
        </p>
      )}
      {history.isSuccess && entries.length === 0 && (
        <p className="text-sm text-text-muted">{t('crm.history.none')}</p>
      )}
      <ol className="flex flex-col gap-2">
        {entries.map((entry) => (
          <li
            key={`${entry.at}:${entry.event}:${entry.aura?.run ?? ''}:${String(entry.changes.length)}`}
            className="rounded-md border border-border px-2.5 py-2 text-sm"
          >
            <Entry entity={entity} entry={entry} schema={schema} />
          </li>
        ))}
      </ol>
      {history.hasNextPage && (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="mt-2"
          disabled={history.isFetchingNextPage}
          onClick={() => {
            void history.fetchNextPage();
          }}
        >
          {t('crm.history.more')}
        </Button>
      )}
    </Section>
  );
}

function Entry({
  entity,
  entry,
  schema,
}: {
  readonly entity: CRMEntity;
  readonly entry: CRMHistoryEntry;
  readonly schema: CRMSchema | undefined;
}) {
  const { t, i18n } = useTranslation();
  const now = useNow(60_000);
  return (
    <>
      <div className="flex flex-wrap items-center gap-x-1.5 gap-y-1">
        <span className="font-medium text-text">{entry.by}</span>
        <span className="text-text-muted">
          {t(`crm.history.events.${entry.event}`, { defaultValue: entry.event })}
        </span>
        {entry.aura !== null && (
          <Badge variant="info" title={t('crm.history.viaAuraHint', { name: entry.by })}>
            <Bot aria-hidden="true" />
            {t('crm.history.viaAura')}
          </Badge>
        )}
        <time
          dateTime={entry.at}
          title={new Date(entry.at).toLocaleString(i18n.language)}
          className="ml-auto text-xs text-text-muted"
        >
          {relativeTime(entry.at, now, i18n.language)}
        </time>
      </div>
      {entry.changes.length > 0 && (
        <ul className="mt-1 flex flex-col gap-0.5 text-xs text-text-muted">
          {entry.changes.map((change) => (
            <Change key={change.field} entity={entity} change={change} schema={schema} />
          ))}
        </ul>
      )}
    </>
  );
}

type FieldChange = CRMHistoryEntry['changes'][number];

/** One changed field: Relaticle names a custom field by its name, the schema says its type. */
function Change({
  entity,
  change,
  schema,
}: {
  readonly entity: CRMEntity;
  readonly change: FieldChange;
  readonly schema: CRMSchema | undefined;
}) {
  const { t, i18n } = useTranslation();
  const [code, field] = Object.entries(schema?.custom_fields ?? {}).find(
    ([, candidate]) => candidate.name === change.field,
  ) ?? ['', undefined];
  const currency = useCRMCurrency(entity, code);
  const shown = (value: string | null) =>
    value === null
      ? t('crm.history.empty')
      : historyValue(value, field?.type, i18n.language, currency);
  return (
    <li className="break-words">
      <span className="text-text">
        {t(`crm.history.fields.${change.field}`, { defaultValue: change.field })}
      </span>
      {': '}
      {shown(change.old)} → {shown(change.new)}
    </li>
  );
}
