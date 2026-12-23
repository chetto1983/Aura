import { useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react';
import { useMutation } from '@tanstack/react-query';
import { Plus, Trash2, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  createCRMRecord,
  deleteCRMRecord,
  updateCRMRecord,
  type CRMKind,
  type CRMSchema,
  type CRMSchemaField,
  type CRMShow,
  type CRMWrite,
} from './crmApi';
import {
  fieldKind,
  FORM_RELATIONS,
  formWrite,
  isNoop,
  listInputType,
  NAME_FIELD,
  type CRMForm,
  type FormValue,
  type Relation,
  unwritablePhones,
} from './crmForm';
import { crmErrorText } from './crmModel';
import { CRMAssignee } from './CRMAssignee';
import { CRMOptionHelp } from './CRMOptionHelp';
import { CRMRecordPicker, type PickedEntity } from './CRMRecordPicker';
import { CRMRichInput, type CRMAttaching } from './CRMRichInput';
import { shownPhone } from './phone';
import { mailEditorDrops } from '@/components/mailHtml';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group';

interface Props {
  readonly entity: CRMKind;
  /** The record's id, null for a new one. */
  readonly id: string | null;
  readonly schema: CRMSchema;
  readonly start: CRMForm;
  /** What a new record carries besides its fields: a note's or a task's link to the record it is
   * added on. */
  readonly links?: CRMWrite;
  readonly onCancel: () => void;
  readonly onSaved: (saved: CRMShow['data']) => void;
  /** Called once the record is deleted; an existing record's form offers the delete. */
  readonly onDeleted: () => void;
  /** Told whether the form holds a change, new record or existing, which leaving it would lose. */
  readonly onTyped?: (typed: boolean) => void;
}

const PICKED: Readonly<Record<Relation, PickedEntity>> = {
  company: 'companies',
  contact: 'people',
};

/** A record's fields, editable in place: the name (a note's or a task's title), the records it
 * links to (a person's company, a deal's company and contact), and the schema's fields each in the
 * input its type takes. A save sends only what changed. */
export function CRMRecordForm({
  entity,
  id,
  schema,
  start,
  links,
  onCancel,
  onSaved,
  onDeleted,
  onTyped,
}: Props) {
  const { t } = useTranslation();
  const base = useId();
  // The record as the form opened on it. A refetch while editing (another person's change) moves
  // the start prop, not this: a save still sends only what this person changed.
  const [origin] = useState(start);
  const [form, setForm] = useState(start);
  // Read off the record as it arrived and as it is now, not the form: a rich text holding what the
  // editor cannot keep (an image, a heading, a table) is shown and never edited or written, so a
  // save cannot erase it, even one a refetch brought while the form was open.
  const locked = useMemo(() => lockedFields([origin, start], schema), [origin, start, schema]);
  const nameRef = useRef<HTMLInputElement>(null);
  // The form opens on a click (Edit, New contact): the name is where the typing starts.
  useEffect(() => {
    nameRef.current?.focus();
  }, []);
  const relations = FORM_RELATIONS[entity];
  const write = formWrite(origin, withoutLocked(form, origin, locked), schema, id === null, entity);
  // Against where the form started, for a new record too: what it started with was not typed.
  const typed = !isNoop(
    formWrite(origin, withoutLocked(form, origin, locked), schema, false, entity),
  );
  useEffect(() => {
    onTyped?.(typed);
    return () => {
      onTyped?.(false);
    };
  }, [typed, onTyped]);
  const save = useMutation({
    mutationFn: () =>
      id === null
        ? createCRMRecord(entity, { ...write, ...links })
        : updateCRMRecord(entity, id, write),
    onSuccess: (saved) => {
      onSaved(saved.data);
    },
  });
  // Files on their way to the CRM: each one's link lands in its text only when its upload ends.
  const [uploads, setUploads] = useState(0);
  const attaching: CRMAttaching = {
    saving: save.isPending,
    onUploading: (uploading) => {
      setUploads((n) => n + (uploading ? 1 : -1));
    },
  };
  const setField = (code: string, value: FormValue) => {
    setForm((current) => ({ ...current, fields: { ...current.fields, [code]: value } }));
  };
  const blocked =
    form.name.trim() === '' ||
    isNoop(write) ||
    unwritablePhones(write, schema) ||
    save.isPending ||
    uploads > 0;
  return (
    <form
      aria-label={id === null ? t(`crm.form.new.${entity}`) : t('crm.form.edit')}
      className="flex min-h-0 flex-1 flex-col"
      onSubmit={(event) => {
        event.preventDefault();
        if (!blocked) save.mutate();
      }}
    >
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-4 py-3">
        <Field id={`${base}-name`} label={t(`crm.columns.${NAME_FIELD[entity]}`)}>
          <Input
            id={`${base}-name`}
            value={form.name}
            required
            maxLength={255}
            ref={nameRef}
            onChange={(event) => {
              setForm((current) => ({ ...current, name: event.target.value }));
            }}
          />
        </Field>
        {relations.map((relation) => (
          <Field key={relation} id={`${base}-${relation}`} label={t(`crm.columns.${relation}`)}>
            <CRMRecordPicker
              id={`${base}-${relation}`}
              entity={PICKED[relation]}
              value={form[relation]}
              onChange={(record) => {
                setForm((current) => ({ ...current, [relation]: record }));
              }}
            />
          </Field>
        ))}
        {(entity === 'tasks' || entity === 'companies') && (
          <Field
            id={`${base}-assignee`}
            label={t(entity === 'tasks' ? 'crm.mine.assignee' : 'crm.record.owner')}
          >
            <CRMAssignee
              id={`${base}-assignee`}
              value={form.assignee}
              onChange={(assignee) => {
                setForm((current) => ({ ...current, assignee }));
              }}
            />
          </Field>
        )}
        {Object.entries(schema.custom_fields).map(([code, field]) => (
          <Field key={code} id={`${base}-${code}`} label={field.name}>
            <FieldInput
              id={`${base}-${code}`}
              code={code}
              field={field}
              locked={locked.has(code)}
              attaching={attaching}
              value={(locked.has(code) ? start : form).fields[code] ?? ''}
              onChange={(value) => {
                setField(code, value);
              }}
            />
          </Field>
        ))}
        {save.isError && (
          <p role="alert" className="text-sm text-danger">
            {crmErrorText(save.error, t)}
          </p>
        )}
      </div>
      <footer className="flex justify-end gap-2 border-t border-border px-4 py-3">
        {id !== null && (
          <DeleteRecord entity={entity} id={id} name={start.name} onDeleted={onDeleted} />
        )}
        <Button type="button" variant="ghost" onClick={onCancel}>
          {t('crm.form.cancel')}
        </Button>
        <Button type="submit" disabled={blocked}>
          {save.isPending ? t('crm.form.saving') : t('crm.form.save')}
        </Button>
      </footer>
    </form>
  );
}

/** The delete, asked once in a dialog that names the record. */
function DeleteRecord({
  entity,
  id,
  name,
  onDeleted,
}: {
  readonly entity: CRMKind;
  readonly id: string;
  readonly name: string;
  readonly onDeleted: () => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const remove = useMutation({
    mutationFn: () => deleteCRMRecord(entity, id),
    onSuccess: () => {
      setOpen(false);
      onDeleted();
    },
  });
  return (
    <ConfirmDialog
      role="alertdialog"
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) remove.reset();
      }}
      trigger={
        <Button type="button" variant="ghost" className="mr-auto text-danger">
          <Trash2 aria-hidden="true" />
          {t('crm.delete.action')}
        </Button>
      }
      title={t('crm.delete.title', { name })}
      description={t('crm.delete.body')}
      cancelLabel={t('crm.form.cancel')}
      confirmLabel={t('crm.delete.confirm')}
      confirmPending={remove.isPending}
      onConfirm={() => {
        remove.mutate();
      }}
    >
      {remove.isError && (
        <p role="alert" className="text-sm text-danger">
          {crmErrorText(remove.error, t)}
        </p>
      )}
    </ConfirmDialog>
  );
}

function Field({
  id,
  label,
  children,
}: {
  readonly id: string;
  readonly label: string;
  readonly children: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id} className="text-xs text-text-muted">
        {label}
      </Label>
      {children}
    </div>
  );
}

/** The rich text fields the editor would lose part of, in any of the record's versions. */
function lockedFields(
  versions: readonly CRMForm[],
  schema: CRMSchema | undefined,
): ReadonlySet<string> {
  return new Set(
    Object.entries(schema?.custom_fields ?? {})
      .filter(([code, field]) =>
        versions.some((version) => {
          const value = version.fields[code];
          return fieldKind(field) === 'rich' && typeof value === 'string' && mailEditorDrops(value);
        }),
      )
      .map(([code]) => code),
  );
}

/** The form with each locked field back as it opened: what was typed there before it locked is
 * not written. */
function withoutLocked(form: CRMForm, origin: CRMForm, locked: ReadonlySet<string>): CRMForm {
  if (locked.size === 0) return form;
  const fields = { ...form.fields };
  for (const code of locked) fields[code] = origin.fields[code] ?? '';
  return { ...form, fields };
}

function FieldInput({
  id,
  code,
  field,
  locked,
  attaching,
  value,
  onChange,
}: {
  readonly id: string;
  readonly code: string;
  readonly field: CRMSchemaField;
  readonly locked: boolean;
  readonly attaching: CRMAttaching;
  readonly value: FormValue;
  readonly onChange: (value: FormValue) => void;
}) {
  const { t } = useTranslation();
  const text = typeof value === 'string' ? value : '';
  switch (fieldKind(field)) {
    case 'rich':
      return (
        <CRMRichInput
          id={id}
          label={field.name}
          locked={locked}
          value={text}
          onChange={onChange}
          attaching={attaching}
        />
      );
    case 'list':
      return (
        <ListInput
          id={id}
          type={listInputType(field)}
          values={Array.isArray(value) ? (value as readonly string[]) : []}
          onChange={onChange}
          {...(field.type === 'phone' ? { tidy: shownPhone } : {})}
        />
      );
    case 'toggle':
      return (
        <Switch
          id={id}
          checked={value === true}
          onCheckedChange={(checked) => {
            onChange(checked);
          }}
        />
      );
    case 'select':
      return (
        <div className="flex gap-2">
          <Select
            id={id}
            value={text}
            onValueChange={onChange}
            className="min-w-0 flex-1"
            options={[
              { value: '', label: '—' },
              ...(field.options ?? []).map((option) => ({ value: option.id, label: option.label })),
            ]}
          />
          <CRMOptionHelp code={code} field={field} chosen={text} />
        </div>
      );
    case 'choices':
      return (
        <ToggleGroup
          id={id}
          type="multiple"
          size="sm"
          variant="outline"
          spacing={1}
          aria-label={field.name}
          className="flex-wrap"
          value={Array.isArray(value) ? [...(value as readonly string[])] : []}
          onValueChange={(picked: string[]) => {
            onChange(picked);
          }}
        >
          {(field.options ?? []).map((option) => (
            <ToggleGroupItem key={option.id} value={option.id}>
              {option.label}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      );
    case 'readonly':
      return <p className="text-sm text-text-muted">{t('crm.form.readonly')}</p>;
    default:
      return (
        <Input
          id={id}
          value={text}
          type={fieldKind(field) === 'text' ? 'text' : fieldKind(field)}
          {...(fieldKind(field) === 'number' ? { inputMode: 'decimal' as const } : {})}
          onChange={(event) => {
            onChange(event.target.value);
          }}
        />
      );
  }
}

/** A field that holds several values (emails, phones, links): one input each, and one more to
 * add. With tidy (a phone), an entry is rewritten as tidy reads it when the input is left, and one
 * it cannot read is flagged once the typing in it is over. */
function ListInput({
  id,
  type,
  values,
  onChange,
  tidy,
}: {
  readonly id: string;
  readonly type: string;
  readonly values: readonly string[];
  readonly onChange: (values: readonly string[]) => void;
  readonly tidy?: (entry: string) => string | null;
}) {
  const { t } = useTranslation();
  const [typing, setTyping] = useState<number | null>(null);
  const shown = values.length === 0 ? [''] : values;
  const replace = (index: number, entry: string) => {
    onChange(shown.map((item, at) => (at === index ? entry : item)));
  };
  return (
    <div className="flex flex-col gap-1.5">
      {shown.map((entry, index) => {
        const tidied = tidy === undefined || entry.trim() === '' ? entry : tidy(entry);
        const invalid = tidied === null && typing !== index;
        const errorId = `${id}-${String(index)}-error`;
        return (
          <div key={index} className="flex flex-col gap-1">
            <div className="flex items-center gap-1.5">
              <Input
                {...(index === 0 ? { id } : {})}
                type={type}
                value={entry}
                aria-invalid={invalid}
                {...(invalid ? { 'aria-describedby': errorId } : {})}
                onFocus={() => {
                  setTyping(index);
                }}
                onBlur={() => {
                  setTyping(null);
                  if (tidied !== null && tidied !== entry) replace(index, tidied);
                }}
                onChange={(event) => {
                  replace(index, event.target.value);
                }}
              />
              {shown.length > 1 && (
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  aria-label={t('crm.form.remove')}
                  onClick={() => {
                    onChange(shown.filter((_, at) => at !== index));
                  }}
                >
                  <X aria-hidden="true" />
                </Button>
              )}
            </div>
            {invalid && (
              <p id={errorId} className="text-xs text-danger">
                {t('crm.form.phoneInvalid')}
              </p>
            )}
          </div>
        );
      })}
      {/* Another entry once the last one holds something: under every empty list field it was a
          row of noise (UI audit 2026-12-08, L2). */}
      {shown.at(-1)?.trim() !== '' && (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="self-start"
          onClick={() => {
            onChange([...shown, '']);
          }}
        >
          <Plus aria-hidden="true" />
          {t('crm.form.add')}
        </Button>
      )}
    </div>
  );
}
