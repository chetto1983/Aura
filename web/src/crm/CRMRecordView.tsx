import type { ReactNode } from 'react';
import { UserPlus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  fieldText,
  type CRMEntity,
  type CRMOption,
  type CRMRelated,
  type CRMSchema,
  type CRMSchemaField,
  type CRMShow,
} from './crmApi';
import { entryHref, fieldKind } from './crmForm';
import { formatAmount, relativeTime } from './crmModel';
import { readablePhones } from './phone';
import { useCRMCurrency } from './useCRMCurrency';
import { Button } from '@/components/ui/button';
import { useNow } from '@/lib/useNow';
import { formatDay, formatMomentDay } from '@/lib/day';

interface Props {
  readonly entity: CRMEntity;
  readonly record: CRMShow['data'];
  readonly schema: CRMSchema | undefined;
  readonly onOpen: (entity: CRMEntity, id: string) => void;
  /** Opens a new person, linked to the company shown, in the panel (#355). */
  readonly onAddPerson: () => void;
  /** What the record carries besides its fields: its tasks and notes. */
  readonly children?: ReactNode;
}

/** A record as Atomic CRM's aside shows one: its fields, a mail or a phone one click away, the
 * records it links to, its tasks and notes, and when and by whom it was added. A company always
 * lists its people, with a way to add one, as Atomic CRM's company page does. */
export function CRMRecordView({ entity, record, schema, onOpen, onAddPerson, children }: Props) {
  const { t, i18n } = useTranslation();
  const now = useNow(60_000);
  const { attributes } = record;
  // A record's company is under its name, in the panel's header; a company's people come next.
  const related: readonly (readonly [string, CRMEntity, readonly CRMRelated[]])[] = [
    [t('crm.columns.contact'), 'people', record.contact ? [record.contact] : []],
    [t('crm.tabs.opportunities'), 'opportunities', record.opportunities ?? []],
  ];
  return (
    <div className="min-h-0 flex-1 overflow-y-auto px-4 py-3">
      <Section title={t('crm.record.fields')}>
        <dl className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-x-3 gap-y-2 text-sm">
          {Object.entries(schema?.custom_fields ?? {}).map(([code, field]) => (
            <div key={code} className="contents">
              <dt className="text-text-muted">{field.name}</dt>
              <dd className="min-w-0 break-words text-text">
                <FieldValue
                  entity={entity}
                  code={code}
                  field={field}
                  value={attributes.custom_fields[code]}
                />
              </dd>
            </div>
          ))}
        </dl>
      </Section>
      {entity === 'companies' && (
        <Section
          title={t('crm.tabs.people')}
          action={
            <Button type="button" size="sm" variant="ghost" onClick={onAddPerson}>
              <UserPlus aria-hidden="true" />
              {t('crm.record.addPerson')}
            </Button>
          }
        >
          {record.people === undefined || record.people.length === 0 ? (
            <p className="text-sm text-text-muted">{t('crm.record.noPeople')}</p>
          ) : (
            <RelatedList target="people" records={record.people} onOpen={onOpen} />
          )}
        </Section>
      )}
      {related
        .filter(([, , records]) => records.length > 0)
        .map(([label, target, records]) => (
          <Section key={label} title={label}>
            <RelatedList target={target} records={records} onOpen={onOpen} />
          </Section>
        ))}
      {children}
      <Section title={t('crm.record.background')}>
        <dl className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-x-3 gap-y-2 text-sm">
          <dt className="text-text-muted">{t('crm.record.added')}</dt>
          <dd className="text-text">
            {formatMomentDay(attributes.created_at, i18n.language)}
            {record.creator ? ` · ${record.creator.name}` : ''}
          </dd>
          <dt className="text-text-muted">{t('crm.record.lastActivity')}</dt>
          <dd className="text-text">{relativeTime(attributes.updated_at, now, i18n.language)}</dd>
          {entity === 'companies' && (
            <>
              <dt className="text-text-muted">{t('crm.record.owner')}</dt>
              <dd className="text-text">{record.accountOwner?.name ?? '—'}</dd>
            </>
          )}
        </dl>
      </Section>
    </div>
  );
}

function RelatedList({
  target,
  records,
  onOpen,
}: {
  readonly target: CRMEntity;
  readonly records: readonly CRMRelated[];
  readonly onOpen: (entity: CRMEntity, id: string) => void;
}) {
  return (
    <ul className="flex flex-col gap-1 text-sm">
      {records.map((item) => (
        <li key={item.id}>
          <button
            type="button"
            className="aura-crm-related w-full rounded-md border border-border px-2.5 py-1.5 text-left wrap-anywhere text-text"
            onClick={() => {
              onOpen(target, item.id);
            }}
          >
            {item.name}
          </button>
        </li>
      ))}
    </ul>
  );
}

export function Section({
  title,
  action,
  children,
}: {
  readonly title: string;
  /** A control beside the title, such as "Add a note". */
  readonly action?: ReactNode;
  readonly children: ReactNode;
}) {
  return (
    <section className="mb-5">
      <div className="mb-2 flex min-h-8 items-center justify-between gap-2">
        <h3 className="text-xs font-medium uppercase tracking-wide text-text-muted">{title}</h3>
        {action}
      </div>
      {children}
    </section>
  );
}

function FieldValue({
  entity,
  code,
  field,
  value,
}: {
  readonly entity: CRMEntity;
  readonly code: string;
  readonly field: CRMSchemaField;
  readonly value: CRMShow['data']['attributes']['custom_fields'][string] | undefined;
}) {
  const { t, i18n } = useTranslation();
  const currency = useCRMCurrency(entity, code);
  if (Array.isArray(value)) {
    const entries = (value as readonly CRMOption[]).map((item) => item.label);
    if (entries.length === 0) return <>—</>;
    if (fieldKind(field) === 'choices') return <Chips labels={entries} />;
    return (
      <ul className="flex flex-col gap-0.5">
        {entries.map((entry) => {
          const href = entryHref(field, entry);
          const shown = field.type === 'phone' ? readablePhones : (text: string) => text;
          return (
            <li key={entry} className="wrap-anywhere">
              {href === null ? (
                shown(entry)
              ) : (
                <a
                  href={href}
                  className="text-accent-text underline decoration-accent-text/40 underline-offset-2 hover:decoration-accent-text"
                  {...(field.type === 'link' || field.type === 'domain'
                    ? { target: '_blank', rel: 'noopener noreferrer' }
                    : {})}
                >
                  {shown(entry)}
                </a>
              )}
            </li>
          );
        })}
      </ul>
    );
  }
  if (typeof value === 'boolean') return <>{value ? t('crm.record.yes') : t('crm.record.no')}</>;
  if (field.type === 'currency' && typeof value === 'number')
    return <>{formatAmount(value, i18n.language, currency)}</>;
  if (field.type === 'date' && typeof value === 'string')
    return <>{formatDay(value.slice(0, 10), i18n.language)}</>;
  const text = fieldText(value);
  return <>{text === '' ? '—' : text}</>;
}

/** A record's tags, each a chip. */
export function Chips({ labels }: { readonly labels: readonly string[] }) {
  return (
    <ul className="flex flex-wrap gap-1">
      {labels.map((label) => (
        <li key={label} className="aura-crm-badge">
          {label}
        </li>
      ))}
    </ul>
  );
}
