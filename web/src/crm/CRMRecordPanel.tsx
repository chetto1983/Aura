import { useQuery } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { fetchCRMRecord, fieldText, type CRMEntity, type CRMSchema } from './crmApi';
import { crmErrorText, formatAmount, formatDay } from './crmModel';
import { Button } from '@/components/ui/button';

/** The relations a record shows beside its fields. */
const RECORD_INCLUDE: Readonly<Record<CRMEntity, readonly string[]>> = {
  people: ['company', 'notes', 'tasks'],
  companies: ['people', 'opportunities', 'notes', 'tasks'],
  opportunities: ['company', 'contact', 'notes', 'tasks'],
};

interface Props {
  readonly entity: CRMEntity;
  readonly id: string;
  readonly schema: CRMSchema | undefined;
  readonly onClose: () => void;
}

/** One record, read with its relations: the fields the schema names, in its order and with its
 * Italian labels, then the related records. */
export function CRMRecordPanel({ entity, id, schema, onClose }: Props) {
  const { t, i18n } = useTranslation();
  const record = useQuery({
    queryKey: ['crm', entity, 'record', id],
    queryFn: () => fetchCRMRecord(entity, id, RECORD_INCLUDE[entity]),
    retry: false,
  });
  const data = record.data?.data;
  const fields = Object.entries(schema?.custom_fields ?? {}).map(([code, field]) => {
    const value = data?.attributes.custom_fields[code];
    if (field.type === 'currency' && typeof value === 'number')
      return [field.name, formatAmount(value, i18n.language)] as const;
    if (field.type === 'date' && typeof value === 'string')
      return [field.name, formatDay(value.slice(0, 10), i18n.language)] as const;
    return [field.name, fieldText(value)] as const;
  });
  const related = [
    [t('crm.columns.company'), data?.company ? [data.company] : []],
    [t('crm.columns.contact'), data?.contact ? [data.contact] : []],
    [t('crm.tabs.people'), data?.people ?? []],
    [t('crm.tabs.opportunities'), data?.opportunities ?? []],
  ] as const;
  return (
    <aside
      aria-label={data?.attributes.name ?? ''}
      className="aura-crm-panel flex w-full min-w-0 flex-col border-l border-border bg-surface md:w-[380px]"
    >
      <header className="flex items-start justify-between gap-3 border-b border-border px-4 py-3">
        <div className="min-w-0">
          <h2 className="truncate text-base font-semibold text-text">
            {data?.attributes.name ?? ''}
          </h2>
          {data !== undefined && (
            <p className="text-xs text-text-muted">
              {t('crm.record.created', {
                date: formatDay(data.attributes.created_at.slice(0, 10), i18n.language),
              })}
            </p>
          )}
        </div>
        <Button
          type="button"
          size="icon"
          variant="ghost"
          aria-label={t('crm.record.close')}
          onClick={onClose}
        >
          <X aria-hidden="true" />
        </Button>
      </header>
      {record.isError && (
        <p role="alert" className="px-4 py-3 text-sm text-danger">
          {crmErrorText(record.error, t)}
        </p>
      )}
      {data !== undefined && (
        <div className="min-h-0 flex-1 overflow-y-auto px-4 py-3">
          <h3 className="mb-2 text-xs font-medium uppercase tracking-wide text-text-muted">
            {t('crm.record.fields')}
          </h3>
          <dl className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-x-3 gap-y-2 text-sm">
            {fields.map(([label, text]) => (
              <div key={label} className="contents">
                <dt className="text-text-muted">{label}</dt>
                <dd className="min-w-0 break-words text-text">{text === '' ? '—' : text}</dd>
              </div>
            ))}
          </dl>
          {related
            .filter(([, records]) => records.length > 0)
            .map(([label, records]) => (
              <section key={label} className="mt-5">
                <h3 className="mb-2 text-xs font-medium uppercase tracking-wide text-text-muted">
                  {label}
                </h3>
                <ul className="flex flex-col gap-1 text-sm">
                  {records.map((item) => (
                    <li
                      key={item.id}
                      className="rounded-md border border-border px-2.5 py-1.5 text-text"
                    >
                      {item.name}
                    </li>
                  ))}
                </ul>
              </section>
            ))}
          <p className="mt-5 text-xs text-text-muted">
            {t('crm.record.notes')}: {data.attributes.notes_count ?? 0} · {t('crm.record.tasks')}:{' '}
            {data.attributes.tasks_count ?? 0}
          </p>
        </div>
      )}
    </aside>
  );
}
