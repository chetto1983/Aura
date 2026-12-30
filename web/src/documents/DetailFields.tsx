import { useId, type ReactNode } from 'react';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { CustomField, DocumentRow, FieldValue, FilterField } from './documentsApi';
import { formOf, guessesOf, TAG_FIELD, type DetailForm } from './detailModel';
import type { DetailNames } from './detailNames';
import { proposedName } from './documentsModel';
import type { DocumentLists } from './useDocumentLists';
import { DocumentLabelPicker } from './DocumentLabelPicker';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { isDay, shortDay } from '@/lib/day';
import { cn } from '@/lib/utils';
import { usePhoneShell } from '@/shell/breakpoints';

interface DetailFieldsProps {
  readonly doc: DocumentRow;
  readonly form: DetailForm;
  readonly onChange: (form: DetailForm) => void;
  readonly lists: DocumentLists['lists'];
  readonly customFields: readonly CustomField[];
  readonly names: DetailNames;
  readonly busy: boolean;
}

const INPUT_TYPE: Readonly<Record<CustomField['data_type'], string>> = {
  date: 'date',
  integer: 'number',
  monetary: 'text',
  text: 'text',
  select: 'text',
};

const DATE_FIELD = 'document_date';

/** A control is a box on a computer, and on a phone the right half of its row. */
const CONTROL =
  'min-h-[44px] w-full border-0 bg-transparent px-0 text-[0.95rem] max-md:font-semibold! md:min-h-[46px] md:rounded-md md:border md:border-border-strong md:bg-surface md:px-3.5';

const PILL =
  'min-h-[44px] rounded-full border border-border px-4 text-sm font-semibold! text-accent-text outline-none hover:bg-surface-2 focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-60 md:min-h-8 md:px-3';

/**
 * The detail's form: who the paper is from, its type, its date and its tags, then the person's own
 * fields, each with what else Aura found under it. A tap on one, as every edit, changes the form only.
 */
export function DetailFields(props: DetailFieldsProps) {
  const { doc, form, onChange, lists, customFields, names, busy } = props;
  const { t, i18n } = useTranslation();
  const phone = usePhoneShell();
  const setSingle = (field: string, key: string) => {
    onChange({ ...form, single: { ...form.single, [field]: key } });
  };
  // A guess already in the form is not offered.
  const inForm = (value: FieldValue) =>
    value.field === TAG_FIELD
      ? form.tags.includes(value.value_key)
      : form.single[value.field] === value.value_key;
  const guesses = (field: string, take: (value: FieldValue) => void) =>
    guessesOf(doc, field)
      .filter((value) => !inForm(value))
      .map((value) => (
        <button
          key={value.value_key}
          type="button"
          disabled={busy}
          onClick={() => {
            take(value);
          }}
          className={PILL}
        >
          {t('documents.detail.maybe', {
            name: proposedName(value.value_key) ?? names.value(field, value.value_key),
          })}
        </button>
      ));
  const takeSingle = (value: FieldValue) => {
    setSingle(value.field, value.value_key);
  };

  const labelSelect = (field: 'type' | 'counterparty', list: FilterField) => {
    const current = form.single[field] ?? '';
    return (
      <Field legend={names.field(field)} under={guesses(field, takeSingle)}>
        <DocumentLabelPicker
          name={names.field(field)}
          kind={field}
          labels={lists[list]}
          currentName={names.value(field, current)}
          value={current}
          disabled={busy}
          className={CONTROL}
          onValueChange={(key) => {
            setSingle(field, key);
          }}
        />
      </Field>
    );
  };

  const textInput = (field: string, type: string) => (
    <Input
      aria-label={names.field(field)}
      type={type}
      value={form.single[field] ?? ''}
      disabled={busy}
      className={cn(CONTROL, 'block')}
      onChange={(event) => {
        setSingle(field, event.target.value);
      }}
    />
  );

  // The day the document has is offered with the others once the form holds another.
  const day = form.single[DATE_FIELD] ?? '';
  const held = formOf(doc).single[DATE_FIELD] ?? '';
  const otherDays = [
    ...new Set([held, ...guessesOf(doc, DATE_FIELD).map((value) => value.value_key)]),
  ].filter((key) => key !== day && isDay(key));

  const tagList = lists.tags.filter((label) => !form.tags.includes(label.id));
  return (
    <div className="flex flex-col md:gap-3.5">
      {labelSelect('counterparty', 'counterparty')}
      {labelSelect('type', 'type')}
      <Field
        legend={names.field(DATE_FIELD)}
        underLabel={t(`documents.detail.${phone ? 'otherDatesShort' : 'otherDates'}`)}
        under={otherDays.map((key) => (
          <button
            key={key}
            type="button"
            disabled={busy}
            onClick={() => {
              setSingle(DATE_FIELD, key);
            }}
            className={PILL}
          >
            {shortDay(key, i18n.language, day)}
          </button>
        ))}
      >
        {textInput(DATE_FIELD, 'date')}
      </Field>
      <Field
        legend={names.field(`${TAG_FIELD}s`)}
        under={guesses(TAG_FIELD, (value) => {
          onChange({ ...form, tags: [...form.tags, value.value_key] });
        })}
      >
        <div className="flex min-h-[46px] items-center gap-2 md:rounded-md md:border md:border-border-strong md:bg-surface md:pl-2.5">
          <span className="flex min-w-0 flex-1 flex-wrap gap-1.5 py-1.5">
            {form.tags.map((id) => {
              const name = names.value(TAG_FIELD, id);
              return (
                <span
                  key={id}
                  className="inline-flex min-w-0 items-center rounded-full bg-surface-3 pl-3 text-sm text-text"
                >
                  <span className="truncate">{name}</span>
                  <button
                    type="button"
                    aria-label={t('documents.detail.removeTag', { name })}
                    disabled={busy}
                    onClick={() => {
                      onChange({ ...form, tags: form.tags.filter((tag) => tag !== id) });
                    }}
                    className="grid h-[44px] w-[44px] shrink-0 place-items-center rounded-full text-text-muted outline-none hover:text-danger focus-visible:ring-2 focus-visible:ring-ring md:size-7"
                  >
                    <X aria-hidden="true" className="size-3.5" />
                  </button>
                </span>
              );
            })}
          </span>
          <DocumentLabelPicker
            name={t('documents.detail.addTagLabel')}
            kind="tag"
            labels={tagList}
            value=""
            className="max-md:-mr-3.5"
            disabled={busy}
            onValueChange={(id) => {
              onChange({ ...form, tags: [...form.tags, id] });
            }}
          />
        </div>
      </Field>
      {customFields.map((cf) => {
        const field = `custom:${cf.id}`;
        return (
          <Field key={cf.id} legend={cf.name} under={guesses(field, takeSingle)}>
            {cf.data_type === 'select' ? (
              <Select
                aria-label={cf.name}
                value={form.single[field] ?? ''}
                disabled={busy}
                className={CONTROL}
                options={[
                  { value: '', label: t('documents.detail.none') },
                  ...(cf.options ?? []).map((option) => ({ value: option, label: option })),
                ]}
                onValueChange={(key) => {
                  setSingle(field, key);
                }}
              />
            ) : (
              textInput(field, INPUT_TYPE[cf.data_type])
            )}
          </Field>
        );
      })}
    </div>
  );
}

/** One field: its name over its control, or at its left on a phone, and what else was found. */
function Field({
  legend,
  under,
  underLabel,
  children,
}: {
  readonly legend: string;
  readonly under: readonly ReactNode[];
  readonly underLabel?: string;
  readonly children: ReactNode;
}) {
  const labelId = useId();
  return (
    <div className="min-w-0">
      <div className="grid min-h-[48px] grid-cols-[7.25rem_minmax(0,1fr)] items-center gap-2.5 border-b border-border md:block md:min-h-0 md:border-0">
        <span className="min-w-0 text-sm break-words text-text-faint md:mb-1 md:block">
          {legend}
        </span>
        {children}
      </div>
      {under.length > 0 && (
        <div
          role="group"
          {...(underLabel === undefined ? {} : { 'aria-labelledby': labelId })}
          className={cn('flex flex-wrap items-center gap-2 py-2 md:pt-1.5 md:pb-0')}
        >
          {underLabel !== undefined && (
            <span id={labelId} className="text-sm text-text-faint">
              {underLabel}
            </span>
          )}
          {under}
        </div>
      )}
    </div>
  );
}
