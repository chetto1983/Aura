import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Check, Eye, EyeOff, ListOrdered, ListPlus, Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { CRMEntity } from '../crmApi';
import { crmErrorText } from '../crmModel';
import { ToolButton } from '../ToolLabel';
import { CRMFieldDelete } from './CRMFieldDelete';
import { CRMOptionsEditor } from './CRMOptionsEditor';
import { newField, newFieldProblem, renameProblem } from './fieldDraft';
import {
  CHOICE_FIELD_TYPES,
  createCRMField,
  fetchCRMFields,
  fieldOptionsSource,
  NEW_FIELD_TYPES,
  updateCRMField,
  type CRMCurrency,
  type CRMField,
  type CRMFieldChange,
  type CRMNewFieldType,
} from './settingsApi';
import { useCapabilities } from '@/admin/useAdmin';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';

/** "Impostazioni CRM", an entity's custom fields: an administrator adds one, renames one, hides one,
 * shows it again, deletes it, or edits a choice field's choices. A hidden field leaves the forms, the table and the agent's schema; its values
 * stay. Each change is applied at once by Relaticle, which keeps a system field's name and
 * visibility. Nobody else sees the button: Relaticle would refuse them anyway. */
export function CRMFieldSettings({ entity }: { readonly entity: CRMEntity }) {
  const { t } = useTranslation();
  const { isAdmin } = useCapabilities();
  const [open, setOpen] = useState(false);
  if (!isAdmin) return null;
  return (
    <>
      <ToolButton
        icon={<ListPlus aria-hidden="true" />}
        label={t('crm.fields.open')}
        onClick={() => {
          setOpen(true);
        }}
      />
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t(`crm.fields.title.${entity}`)}</DialogTitle>
            <DialogDescription>{t('crm.fields.description')}</DialogDescription>
          </DialogHeader>
          {open && <FieldsEditor entity={entity} />}
        </DialogContent>
      </Dialog>
    </>
  );
}

function useFieldsChanged() {
  const client = useQueryClient();
  // The forms, the table's columns and this list all come from under ['crm'].
  return () => client.invalidateQueries({ queryKey: ['crm'] });
}

function FieldsEditor({ entity }: { readonly entity: CRMEntity }) {
  const { t } = useTranslation();
  // The choice field whose choices the dialog shows in place of the list.
  const [choicesOf, setChoicesOf] = useState<CRMField | null>(null);
  const fields = useQuery({
    queryKey: ['crm', 'settings', 'fields', entity],
    queryFn: () => fetchCRMFields(entity),
    retry: false,
  });
  if (fields.data === undefined) {
    return (
      <p role={fields.isError ? 'alert' : 'status'} className="text-sm text-text-muted">
        {fields.isError ? crmErrorText(fields.error, t) : t('crm.loading')}
      </p>
    );
  }
  if (choicesOf !== null) {
    return (
      <section className="grid gap-3" aria-label={t('crm.choices.title', { name: choicesOf.name })}>
        <div className="grid gap-1">
          <h3 className="text-sm font-medium">
            {t('crm.choices.title', { name: choicesOf.name })}
          </h3>
          <p className="text-sm text-text-muted">{t('crm.choices.description')}</p>
        </div>
        <CRMOptionsEditor
          source={fieldOptionsSource(entity, choicesOf.id)}
          words="crm.choices"
          onDone={() => {
            setChoicesOf(null);
          }}
        />
      </section>
    );
  }
  return (
    <div className="grid gap-4">
      {/* What the columns hold; each icon names its action in its tooltip (UI audit 2026-12-08,
          M9). */}
      <div
        aria-hidden="true"
        className="-mb-2 flex gap-1.5 text-xs font-medium tracking-wide text-text-muted uppercase"
      >
        <span className="flex-1 pl-3">{t('crm.fields.columnName')}</span>
        <span className="w-24 text-right">{t('crm.fields.columnType')}</span>
        <span style={{ width: actionsWidth(fields.data.fields) }} />
      </div>
      {/* -m-1 p-1: the scroll box would cut the focus ring of the inputs at its edges. */}
      <ul className="-m-1 grid max-h-80 gap-1.5 overflow-y-auto p-1">
        {fields.data.fields.map((field) => (
          <FieldRow
            key={field.id}
            entity={entity}
            field={field}
            fields={fields.data.fields}
            currencies={fields.data.currencies}
            onChoices={setChoicesOf}
          />
        ))}
      </ul>
      <NewFieldForm entity={entity} fields={fields.data.fields} />
    </div>
  );
}

function FieldRow({
  entity,
  field,
  fields,
  currencies,
  onChoices,
}: {
  readonly entity: CRMEntity;
  readonly field: CRMField;
  readonly fields: readonly CRMField[];
  readonly currencies: readonly CRMCurrency[];
  readonly onChoices: (field: CRMField) => void;
}) {
  const { t } = useTranslation();
  const changed = useFieldsChanged();
  // Only what was typed is kept: a name left alone follows the CRM's, another administrator's
  // rename included.
  const [typed, setTyped] = useState<string | null>(null);
  const name = typed ?? field.name;
  const change = useMutation({
    mutationFn: (what: CRMFieldChange) => updateCRMField(entity, field.id, what),
    onSuccess: async () => {
      await changed();
      setTyped(null);
    },
  });
  const problem = renameProblem(fields, field, name);
  const shown = field.active;
  const anyChoices = fields.some((other) => CHOICE_FIELD_TYPES.includes(other.type));
  return (
    <li className="grid gap-1">
      <form
        className="flex items-center gap-1.5"
        onSubmit={(event) => {
          event.preventDefault();
          if (problem === null) change.mutate({ name: name.trim() });
        }}
      >
        <Input
          value={name}
          aria-label={t('crm.fields.name', { name: field.name })}
          disabled={field.system}
          className={`h-8 flex-1 ${shown ? '' : 'opacity-60'}`}
          onChange={(event) => {
            setTyped(event.target.value);
          }}
        />
        {field.currency !== null && shown ? (
          // An amount's type column is its currency, the one thing about its type to choose.
          <div className="w-24 shrink-0">
            <Select
              size="sm"
              className="w-full text-xs"
              aria-label={t('crm.fields.currencyOf', { name: field.name })}
              value={field.currency}
              disabled={change.isPending}
              options={currencies.map(currencyOption)}
              onValueChange={(currency) => {
                change.mutate({ currency });
              }}
            />
          </div>
        ) : (
          <span className="w-24 truncate text-right text-xs text-text-muted">
            {shown
              ? t(`crm.fields.types.${field.type}`, { defaultValue: field.type })
              : t('crm.fields.hidden')}
          </span>
        )}
        <Button
          type="submit"
          size="icon"
          variant="ghost"
          aria-label={t('crm.fields.rename', { name: field.name })}
          title={t('crm.fields.rename', { name: field.name })}
          disabled={field.system || problem !== null || change.isPending}
        >
          <Check aria-hidden="true" />
        </Button>
        <Button
          type="button"
          size="icon"
          variant="ghost"
          aria-label={t(shown ? 'crm.fields.hide' : 'crm.fields.show', { name: field.name })}
          title={
            field.system
              ? t('crm.fields.system')
              : t(shown ? 'crm.fields.hide' : 'crm.fields.show', { name: field.name })
          }
          disabled={(field.system && shown) || change.isPending}
          onClick={() => {
            change.mutate({ active: !shown });
          }}
        >
          {shown ? <Eye aria-hidden="true" /> : <EyeOff aria-hidden="true" />}
        </Button>
        {CHOICE_FIELD_TYPES.includes(field.type) ? (
          <Button
            type="button"
            size="icon"
            variant="ghost"
            aria-label={t('crm.choices.openFor', { name: field.name })}
            title={t('crm.choices.open')}
            onClick={() => {
              onChoices(field);
            }}
          >
            <ListOrdered aria-hidden="true" />
          </Button>
        ) : (
          anyChoices && <EmptyAction />
        )}
        {field.system ? (
          <EmptyAction />
        ) : (
          <CRMFieldDelete entity={entity} field={field} onDeleted={changed} />
        )}
      </form>
      {problem === 'duplicate' && (
        <p role="status" className="text-xs text-text-muted">
          {t('crm.fields.problem.duplicate')}
        </p>
      )}
      {change.isError && (
        <p role="alert" className="text-xs text-danger">
          {crmErrorText(change.error, t)}
        </p>
      )}
    </li>
  );
}

/** The code in the row, the name beside it in the menu; ICU's name already ends with the code
 * in brackets, which goes. */
function currencyOption(currency: CRMCurrency) {
  return {
    value: currency.code,
    label: currency.code,
    hint: currency.name.replace(/\s*\([A-Z]{3}\)$/, ''),
  };
}

/** The room of a row's icon buttons and the gaps between them: rename, show and delete, and the
 * choices on a dialog that lists a choice field (FieldRow keeps every row's count the same). The
 * header's own gap stands for the one before the first button. */
function actionsWidth(fields: readonly CRMField[]): number {
  const anyChoices = fields.some((field) => CHOICE_FIELD_TYPES.includes(field.type));
  const icons = anyChoices ? 4 : 3;
  return icons * 44 + (icons - 1) * 6;
}

/** The room of an icon button a row does not have, so every row's name is as wide as the others. */
function EmptyAction() {
  return <span aria-hidden="true" className="h-[44px] w-[44px] shrink-0" />;
}

function NewFieldForm({
  entity,
  fields,
}: {
  readonly entity: CRMEntity;
  readonly fields: readonly CRMField[];
}) {
  const { t } = useTranslation();
  const changed = useFieldsChanged();
  const [name, setName] = useState('');
  const [type, setType] = useState<CRMNewFieldType>('text');
  const [choices, setChoices] = useState('');
  const create = useMutation({
    mutationFn: () => createCRMField(entity, newField(name, type, choices)),
    onSuccess: async () => {
      setName('');
      setChoices('');
      await changed();
    },
  });
  const problem = newFieldProblem(fields, name, type, choices);
  return (
    <form
      className="grid gap-2 border-t border-border pt-3"
      onSubmit={(event) => {
        event.preventDefault();
        if (problem === null) create.mutate();
      }}
    >
      <div className="flex gap-1.5">
        <Input
          value={name}
          aria-label={t('crm.fields.newName')}
          placeholder={t('crm.fields.newName')}
          className="h-8 flex-1"
          onChange={(event) => {
            setName(event.target.value);
          }}
        />
        <div className="w-32">
          <Select
            size="sm"
            aria-label={t('crm.fields.newType')}
            value={type}
            options={NEW_FIELD_TYPES.map((value) => ({
              value,
              label: t(`crm.fields.types.${value}`),
            }))}
            onValueChange={(value) => {
              setType(value as CRMNewFieldType);
            }}
          />
        </div>
      </div>
      {CHOICE_FIELD_TYPES.includes(type) && (
        <Textarea
          value={choices}
          aria-label={t('crm.fields.choices')}
          placeholder={t('crm.fields.choices')}
          rows={3}
          onChange={(event) => {
            setChoices(event.target.value);
          }}
        />
      )}
      {name.trim() !== '' && problem !== null && (
        <p role="status" className="text-xs text-text-muted">
          {t(`crm.fields.problem.${problem}`)}
        </p>
      )}
      {create.isError && (
        <p role="alert" className="text-xs text-danger">
          {crmErrorText(create.error, t)}
        </p>
      )}
      <Button
        type="submit"
        size="sm"
        className="justify-self-end"
        disabled={problem !== null || create.isPending}
      >
        <Plus aria-hidden="true" />
        {create.isPending ? t('crm.fields.adding') : t('crm.fields.add')}
      </Button>
    </form>
  );
}
