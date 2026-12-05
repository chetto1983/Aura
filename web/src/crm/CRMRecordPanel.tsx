import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Pencil, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { fieldText, fetchCRMRecord, type CRMEntity, type CRMSchema, type CRMShow } from './crmApi';
import { CRMAvatar } from './CRMCells';
import { startForm } from './crmForm';
import { crmErrorText } from './crmModel';
import { CRMRecordForm } from './CRMRecordForm';
import { CRMRecordView } from './CRMRecordView';
import { Button } from '@/components/ui/button';

/** The relations and counts a record shows beside its fields. */
const RECORD_INCLUDE: Readonly<Record<CRMEntity, readonly string[]>> = {
  people: ['company', 'creator', 'notesCount', 'tasksCount'],
  companies: ['people', 'opportunities', 'creator', 'accountOwner', 'notesCount', 'tasksCount'],
  opportunities: ['company', 'contact', 'creator', 'notesCount', 'tasksCount'],
};

/** Contacts and companies are written from the cockpit; deals from Task 3 on. */
export const WRITABLE: ReadonlySet<CRMEntity> = new Set(['people', 'companies']);

interface Props {
  readonly entity: CRMEntity;
  /** The record shown, or null for a new one. */
  readonly id: string | null;
  readonly schema: CRMSchema | undefined;
  readonly onClose: () => void;
  readonly onOpen: (entity: CRMEntity, id: string) => void;
}

/** One record beside the list: read with its relations, edited in place, or a new one. */
export function CRMRecordPanel({ entity, id, schema, onClose, onOpen }: Props) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const [editing, setEditing] = useState(false);
  const record = useQuery({
    queryKey: ['crm', entity, 'record', id],
    queryFn: () => fetchCRMRecord(entity, id ?? '', RECORD_INCLUDE[entity]),
    enabled: id !== null,
    retry: false,
  });
  const data = record.data?.data;
  const creating = id === null;
  const title = creating ? t(`crm.form.new.${entity}`) : (data?.attributes.name ?? '');

  function saved(next: CRMShow['data']) {
    setEditing(false);
    // A save changes the list it is in, the record, and the counts on the records it links to.
    void client.invalidateQueries({ queryKey: ['crm'] });
    if (creating) onOpen(entity, next.id);
  }

  return (
    <aside
      aria-label={title}
      className="aura-crm-panel flex w-full min-w-0 flex-col border-l border-border bg-surface md:w-[400px]"
    >
      <header className="flex items-start gap-3 border-b border-border px-4 py-3">
        {!creating && data !== undefined && entity !== 'opportunities' && (
          <CRMAvatar name={data.attributes.name} size="lg" />
        )}
        <div className="min-w-0 flex-1">
          <h2 className="line-clamp-2 text-base font-semibold break-words text-text">{title}</h2>
          {/* While editing, the header leads nowhere: a click would drop the edit. */}
          {!creating && !editing && data !== undefined && (
            <Subtitle entity={entity} record={data} onOpen={onOpen} />
          )}
        </div>
        {!creating && !editing && data !== undefined && WRITABLE.has(entity) && (
          <Button
            type="button"
            size="icon"
            variant="ghost"
            aria-label={t('crm.form.edit')}
            onClick={() => {
              setEditing(true);
            }}
          >
            <Pencil aria-hidden="true" />
          </Button>
        )}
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
      {creating || (editing && data !== undefined) ? (
        <CRMRecordForm
          key={`${entity}:${id ?? 'new'}`}
          entity={entity}
          id={id}
          schema={schema}
          start={startForm(data, schema)}
          onCancel={() => {
            if (creating) onClose();
            else setEditing(false);
          }}
          onSaved={saved}
        />
      ) : (
        data !== undefined && (
          <CRMRecordView entity={entity} record={data} schema={schema} onOpen={onOpen} />
        )
      )}
    </aside>
  );
}

/** Under a person's name, their role and the company it links to; under a company's, its
 * domain. */
function Subtitle({
  entity,
  record,
  onOpen,
}: {
  readonly entity: CRMEntity;
  readonly record: CRMShow['data'];
  readonly onOpen: (entity: CRMEntity, id: string) => void;
}) {
  const { t } = useTranslation();
  const fields = record.attributes.custom_fields;
  if (entity === 'companies') {
    return <p className="line-clamp-2 text-sm text-text-muted">{fieldText(fields.domains)}</p>;
  }
  const role = fieldText(fields.job_title);
  const company = record.company;
  return (
    <p className="line-clamp-2 text-sm text-text-muted">
      {role}
      {role !== '' && company ? ` ${t('crm.row.at')} ` : ''}
      {company && (
        <button
          type="button"
          className="text-accent-text underline decoration-accent-text/40 underline-offset-2 hover:decoration-accent-text"
          onClick={() => {
            onOpen('companies', company.id);
          }}
        >
          {company.name}
        </button>
      )}
    </p>
  );
}
