import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Contact, Pencil, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  accountQuery,
  fetchCRMRecord,
  fetchCRMSchema,
  fieldText,
  linkTo,
  type CRMEntity,
  type CRMRecord,
  type CRMSchema,
  type CRMShow,
} from './crmApi';
import { CRMAvatar } from './CRMCells';
import { CRMRecordActivity, type LinkedKind } from './CRMRecordActivity';
import { CRMRecordHistory } from './CRMRecordHistory';
import { startForm, type CRMForm } from './crmForm';
import { crmErrorText } from './crmModel';
import { CRMRecordForm } from './CRMRecordForm';
import { CRMRecordView } from './CRMRecordView';
import { downloadVCard } from './crmVCard';
import { usePanelExit } from './usePanelExit';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

/** The relations and counts a record shows beside its fields. */
const RECORD_INCLUDE: Readonly<Record<CRMEntity, readonly string[]>> = {
  people: ['company', 'creator'],
  companies: ['people', 'opportunities', 'creator', 'accountOwner'],
  opportunities: ['company', 'contact', 'creator'],
};

/** A note or a task open in the panel's form, on the record shown, null record for a new one; or
 * a new person of the company shown (#355). */
type LinkedEdit =
  | { readonly kind: LinkedKind; readonly record: CRMRecord | null }
  | { readonly kind: 'people'; readonly record: null };

interface Props {
  readonly entity: CRMEntity;
  /** The record shown, or null for a new one. */
  readonly id: string | null;
  readonly schema: CRMSchema | undefined;
  /** Why the schema is missing, if its read failed: the workspace offers the retry. */
  readonly schemaError: Error | null;
  readonly onClose: () => void;
  readonly onOpen: (entity: CRMEntity, id: string) => void;
}

/** One record beside the list: read with its relations, edited in place, or a new one. */
export function CRMRecordPanel({ entity, id, schema, schemaError, onClose, onOpen }: Props) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const [editing, setEditing] = useState(false);
  const [linked, setLinked] = useState<LinkedEdit | null>(null);
  const linkedSchema = useQuery({
    queryKey: ['crm', linked?.kind, 'schema'],
    queryFn: () => fetchCRMSchema(linked?.kind ?? 'notes'),
    enabled: linked !== null,
  });
  const creating = id === null;
  // A task's assignees come only with a show: a list expands no to-many relation. A new task, and
  // a new company, are their writer's.
  const task = linked?.kind === 'tasks' ? linked.record : undefined;
  const ownsNew = creating && entity === 'companies';
  const account = useQuery({ ...accountQuery, enabled: task === null || ownsNew });
  const taskRecord = useQuery({
    queryKey: ['crm', 'tasks', 'record', task?.id, 'assignees'],
    queryFn: () => fetchCRMRecord('tasks', task?.id ?? '', ['assignees']),
    enabled: task != null,
    retry: false,
  });
  const record = useQuery({
    queryKey: ['crm', entity, 'record', id],
    queryFn: () => fetchCRMRecord(entity, id ?? '', RECORD_INCLUDE[entity]),
    enabled: id !== null,
    retry: false,
  });
  const data = record.data?.data;
  const title = creating ? t(`crm.form.new.${entity}`) : (data?.attributes.name ?? '');
  // The innermost step, as its own Annulla leaves it.
  function back() {
    if (linked !== null) setLinked(null);
    else if (editing) setEditing(false);
    else onClose();
  }
  const exit = usePanelExit(back);

  function saved(next: CRMShow['data']) {
    setEditing(false);
    // A save changes the list it is in, the record, and the records it links to.
    void client.invalidateQueries({ queryKey: ['crm'] });
    if (creating) onOpen(entity, next.id);
  }

  /** Where the note's or task's form starts, once what it needs has arrived. */
  function linkedStart(): CRMForm | undefined {
    if (linked === null || linkedSchema.data === undefined) return undefined;
    if (linked.kind === 'people') {
      if (data === undefined) return undefined;
      return {
        ...startForm('people', undefined, linkedSchema.data),
        company: { id: data.id, name: data.attributes.name },
      };
    }
    if (task === undefined)
      return startForm(linked.kind, linked.record ?? undefined, linkedSchema.data);
    if (task === null) {
      if (account.isPending) return undefined;
      return {
        ...startForm('tasks', undefined, linkedSchema.data),
        assignee: account.data?.user.id ?? '',
      };
    }
    const shown = taskRecord.data?.data;
    return shown === undefined ? undefined : startForm('tasks', shown, linkedSchema.data);
  }
  const start = linkedStart();

  /** Where the record's own form starts: a new company waits for the writer it is given to. */
  function recordStart(): CRMForm | undefined {
    const empty = startForm(entity, data, schema);
    if (!ownsNew) return empty;
    return account.isPending ? undefined : { ...empty, assignee: account.data?.user.id ?? '' };
  }
  const ownStart = recordStart();

  function linkedSaved() {
    setLinked(null);
    void client.invalidateQueries({ queryKey: ['crm'] });
  }

  return (
    <aside
      aria-label={title}
      className="aura-crm-panel flex w-full min-w-0 flex-col border-l border-border bg-surface max-md:fixed max-md:inset-0 max-md:z-40 md:w-[400px]"
    >
      <header className="flex items-start gap-3 border-b border-border px-4 py-3">
        {!creating && data !== undefined && entity !== 'opportunities' && (
          <CRMAvatar name={data.attributes.name} size="lg" />
        )}
        <div className="min-w-0 flex-1">
          {/* Never clamped: the panel is where a record's whole name is read (UI audit H2). */}
          <h2 className="text-base font-semibold wrap-anywhere text-text">{title}</h2>
          {/* While editing, the header leads nowhere: a click would drop the edit. */}
          {!creating && !editing && data !== undefined && (
            <Subtitle
              entity={entity}
              record={data}
              // Another record replaces the panel, and a linked form under it.
              onOpen={(to, toId) => {
                exit.leave(() => {
                  onOpen(to, toId);
                });
              }}
            />
          )}
        </div>
        {entity === 'people' && !creating && data !== undefined && (
          <Button
            type="button"
            size="icon"
            variant="ghost"
            aria-label={t('crm.files.vcard')}
            title={t('crm.files.vcard')}
            onClick={() => {
              downloadVCard(data);
            }}
          >
            <Contact aria-hidden="true" />
          </Button>
        )}
        {!creating && !editing && linked === null && data !== undefined && (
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
          onClick={() => {
            exit.leave(onClose);
          }}
        >
          <X aria-hidden="true" />
        </Button>
      </header>
      {record.isError && (
        <p role="alert" className="px-4 py-3 text-sm text-danger">
          {crmErrorText(record.error, t)}
        </p>
      )}
      {taskRecord.isError && (
        <p role="alert" className="px-4 py-3 text-sm text-danger">
          {crmErrorText(taskRecord.error, t)}
        </p>
      )}
      {linked !== null && id !== null ? (
        start !== undefined &&
        linkedSchema.data !== undefined && (
          <>
            <h3 className="px-4 pt-3 text-sm font-semibold break-words text-text">
              {linked.record?.attributes.title ?? t(`crm.form.new.${linked.kind}`)}
            </h3>
            <CRMRecordForm
              key={`${linked.kind}:${linked.record?.id ?? 'new'}`}
              entity={linked.kind}
              id={linked.record?.id ?? null}
              schema={linkedSchema.data}
              start={start}
              {...(linked.record === null && linked.kind !== 'people'
                ? { links: linkTo(entity, id) }
                : {})}
              onTyped={exit.onTyped}
              onCancel={() => {
                exit.leave(back);
              }}
              onSaved={linkedSaved}
              onDeleted={linkedSaved}
            />
          </>
        )
      ) : creating || (editing && data !== undefined) ? (
        // The form starts from the schema's fields: opened before the schema, it would start them
        // empty and a save would send each one as cleared.
        schema === undefined || ownStart === undefined ? (
          schemaError !== null ? (
            <p role="alert" className="px-4 py-3 text-sm text-danger">
              {crmErrorText(schemaError, t)}
            </p>
          ) : (
            <p role="status" className="px-4 py-3 text-sm text-text-muted">
              {t('crm.loading')}
            </p>
          )
        ) : (
          <CRMRecordForm
            key={`${entity}:${id ?? 'new'}`}
            entity={entity}
            id={id}
            schema={schema}
            start={ownStart}
            onTyped={exit.onTyped}
            onCancel={() => {
              exit.leave(back);
            }}
            onSaved={saved}
            onDeleted={() => {
              onClose();
              // Refetching the record would only ask the CRM for what it just deleted: a 422.
              void client.invalidateQueries({
                queryKey: ['crm'],
                predicate: (query) => query.queryKey[3] !== id,
              });
            }}
          />
        )
      ) : (
        data !== undefined && (
          <CRMRecordView
            entity={entity}
            record={data}
            schema={schema}
            onOpen={onOpen}
            onAddPerson={() => {
              setLinked({ kind: 'people', record: null });
            }}
          >
            <CRMRecordActivity
              entity={entity}
              id={data.id}
              onEdit={(kind, record) => {
                setLinked({ kind, record });
              }}
            />
            <CRMRecordHistory entity={entity} id={data.id} schema={schema} />
          </CRMRecordView>
        )
      )}
      <ConfirmDialog
        role="alertdialog"
        open={exit.asking}
        onOpenChange={(open) => {
          if (!open) exit.keep();
        }}
        title={t('crm.discard.title')}
        description={t('crm.discard.body')}
        cancelLabel={t('crm.discard.keep')}
        confirmLabel={t('crm.discard.confirm')}
        onConfirm={exit.discard}
      />
    </aside>
  );
}

/** Under a person's name, their role and the company it links to; under a company's, its
 * domain. The company is a line of its own: clamped after a long role, it was cut away. */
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
    <div className="text-sm text-text-muted">
      {role !== '' && (
        <p className="line-clamp-2">
          {role}
          {company ? ` ${t('crm.row.at')}` : ''}
        </p>
      )}
      {company && (
        <button
          type="button"
          className="block text-left wrap-anywhere text-accent-text underline decoration-accent-text/40 underline-offset-2 hover:decoration-accent-text"
          onClick={() => {
            onOpen('companies', company.id);
          }}
        >
          {company.name}
        </button>
      )}
    </div>
  );
}
