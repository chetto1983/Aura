import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  fetchCRMSchema,
  fetchLinked,
  fieldText,
  updateCRMRecord,
  type CRMEntity,
  type CRMOption,
  type CRMRecord,
} from './crmApi';
import { crmErrorText, formatDay } from './crmModel';
import { Section } from './CRMRecordView';
import { RichTextEditor } from '@/components/RichTextEditor';
import { blankHtml } from '@/components/mailHtml';
import { Button } from '@/components/ui/button';
import { Select } from '@/components/ui/select';

export type LinkedKind = 'notes' | 'tasks';

interface Props {
  readonly entity: CRMEntity;
  readonly id: string;
  /** Opens a note or a task in the panel's form; null for a new one. */
  readonly onEdit: (kind: LinkedKind, record: CRMRecord | null) => void;
}

/** A record's tasks and notes, as Atomic CRM shows them beside a contact: each task with its
 * status, due day and priority, each note with its text; a click opens one in the form. */
export function CRMRecordActivity({ entity, id, onEdit }: Props) {
  return (
    <>
      <Linked kind="tasks" entity={entity} id={id} onEdit={onEdit} />
      <Linked kind="notes" entity={entity} id={id} onEdit={onEdit} />
    </>
  );
}

const TEXT: Readonly<Record<LinkedKind, { readonly add: string; readonly none: string }>> = {
  tasks: { add: 'crm.record.addTask', none: 'crm.record.noTasks' },
  notes: { add: 'crm.record.addNote', none: 'crm.record.noNotes' },
};

function Linked({ kind, entity, id, onEdit }: Props & { readonly kind: LinkedKind }) {
  const { t } = useTranslation();
  const list = useQuery({
    queryKey: ['crm', kind, 'linked', entity, id],
    queryFn: () => fetchLinked(kind, entity, id),
  });
  const items = list.data?.items ?? [];
  return (
    <Section
      title={t(`crm.record.${kind}`)}
      action={
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            onEdit(kind, null);
          }}
        >
          <Plus aria-hidden="true" />
          {t(TEXT[kind].add)}
        </Button>
      }
    >
      {list.isError && (
        <p role="alert" className="text-sm text-danger">
          {crmErrorText(list.error, t)}
        </p>
      )}
      {list.isSuccess && items.length === 0 && (
        <p className="text-sm text-text-muted">{t(TEXT[kind].none)}</p>
      )}
      <ul className="flex flex-col gap-2">
        {items.map((item) => (
          <li key={item.id} className="rounded-md border border-border px-2.5 py-2 text-sm">
            {kind === 'tasks' ? (
              <Task task={item} onEdit={onEdit} />
            ) : (
              <Note note={item} onEdit={onEdit} />
            )}
          </li>
        ))}
      </ul>
    </Section>
  );
}

function Title({ record, onOpen }: { readonly record: CRMRecord; readonly onOpen: () => void }) {
  return (
    <button
      type="button"
      className="min-w-0 text-left font-medium break-words text-text hover:underline"
      onClick={onOpen}
    >
      {record.attributes.title}
    </button>
  );
}

function optionId(value: unknown): string {
  return typeof value === 'object' && value !== null && 'id' in value
    ? (value as CRMOption).id
    : '';
}

/** A task: its status changed in place, as a choice of the CRM's own options. */
function Task({ task, onEdit }: { readonly task: CRMRecord; readonly onEdit: Props['onEdit'] }) {
  const { t, i18n } = useTranslation();
  const client = useQueryClient();
  const schema = useQuery({
    queryKey: ['crm', 'tasks', 'schema'],
    queryFn: () => fetchCRMSchema('tasks'),
  });
  const fields = task.attributes.custom_fields;
  const status = useMutation({
    mutationFn: (value: string) =>
      updateCRMRecord('tasks', task.id, { custom_fields: { status: value === '' ? null : value } }),
    onSettled: () => client.invalidateQueries({ queryKey: ['crm'] }),
  });
  const due = typeof fields.due_date === 'string' ? fields.due_date.slice(0, 10) : '';
  const priority = fieldText(fields.priority);
  return (
    <div className="flex flex-col gap-1.5">
      <Title
        record={task}
        onOpen={() => {
          onEdit('tasks', task);
        }}
      />
      <div className="flex flex-wrap items-center gap-2 text-xs text-text-muted">
        <Select
          size="sm"
          className="w-auto min-w-32"
          aria-label={t('crm.record.status', { title: task.attributes.title })}
          value={status.isPending ? status.variables : optionId(fields.status)}
          disabled={status.isPending}
          onValueChange={(value) => {
            status.mutate(value);
          }}
          options={[
            { value: '', label: '—' },
            ...(schema.data?.custom_fields.status?.options ?? []).map((option) => ({
              value: option.id,
              label: option.label,
            })),
          ]}
        />
        {due !== '' && <span>{t('crm.record.due', { day: formatDay(due, i18n.language) })}</span>}
        {priority !== '' && <span className="aura-crm-badge">{priority}</span>}
      </div>
      {status.isError && (
        <p role="alert" className="text-xs text-danger">
          {crmErrorText(status.error, t)}
        </p>
      )}
    </div>
  );
}

/** A note: its title, the day it was written and by whom, and its text as the CRM stored it. */
function Note({ note, onEdit }: { readonly note: CRMRecord; readonly onEdit: Props['onEdit'] }) {
  const { i18n } = useTranslation();
  const body = fieldText(note.attributes.custom_fields.body);
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-baseline justify-between gap-2">
        <Title
          record={note}
          onOpen={() => {
            onEdit('notes', note);
          }}
        />
        <span className="shrink-0 text-xs text-text-muted">
          {formatDay(note.attributes.created_at.slice(0, 10), i18n.language)}
          {note.creator ? ` · ${note.creator.name}` : ''}
        </span>
      </div>
      {body !== '' && !blankHtml(body) && (
        <RichTextEditor
          // The editor reads its value once: an edited note is a new document.
          key={note.attributes.updated_at}
          readOnly
          format="html"
          value={body}
          onChange={() => undefined}
          label={note.attributes.title ?? ''}
          contentClassName="text-sm [&_a]:text-text [&_a]:underline"
        />
      )}
    </div>
  );
}
