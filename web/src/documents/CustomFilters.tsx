import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { CustomField, DocumentsFilter } from './documentsApi';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import {
  Dialog,
  DialogContent,
  type DialogContentProps,
  DialogFooter,
  DialogTitle,
} from '@/components/ui/dialog';

export function CustomValueInput({
  field,
  value,
  onChange,
}: {
  readonly field: CustomField;
  readonly value: string;
  readonly onChange: (value: string) => void;
}) {
  return field.data_type === 'select' ? (
    <Select
      aria-label={field.name}
      value={value}
      options={(field.options ?? []).map((option) => ({ value: option, label: option }))}
      onValueChange={onChange}
    />
  ) : (
    <Input
      aria-label={field.name}
      type={field.data_type === 'date' ? 'date' : field.data_type === 'integer' ? 'number' : 'text'}
      step={field.data_type === 'integer' ? 1 : undefined}
      value={value}
      onChange={(event) => {
        onChange(event.target.value);
      }}
    />
  );
}

/** The custom filters in force, each removed by a click. */
export function CustomFilterChips({
  fields,
  filter,
  onChange,
}: {
  readonly fields: readonly CustomField[];
  readonly filter: DocumentsFilter;
  readonly onChange: (filter: DocumentsFilter) => void;
}) {
  const { t } = useTranslation();
  return filter.custom.map((item, index) => (
    <Button
      key={`${item.field}:${String(index)}`}
      variant="outline"
      size="sm"
      className="shrink-0 rounded-full border-info/60 bg-info/10"
      onClick={() => {
        onChange({ ...filter, custom: filter.custom.filter((_, i) => i !== index) });
      }}
    >
      {fields.find((cf) => `custom:${cf.id}` === item.field)?.name ?? t('documents.unknownLabel')}:{' '}
      {item.operator === 'unassigned' ? t('documents.filters.unassigned') : item.value} ×
    </Button>
  ));
}

/** The form that adds a filter on a custom field. */
export function CustomFilterDialog({
  fields,
  filter,
  onChange,
  onClose,
  onCloseAutoFocus,
}: {
  readonly fields: readonly CustomField[];
  readonly filter: DocumentsFilter;
  readonly onChange: (filter: DocumentsFilter) => void;
  readonly onClose: () => void;
  readonly onCloseAutoFocus: NonNullable<DialogContentProps['onCloseAutoFocus']>;
}) {
  const { t } = useTranslation();
  const [fieldId, setFieldId] = useState('');
  const [operator, setOperator] = useState<'eq' | 'unassigned'>('eq');
  const [value, setValue] = useState('');
  const field = fields.find((item) => item.id === fieldId) ?? fields[0];
  if (!field) return null;
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent
        aria-describedby={undefined}
        showCloseButton={false}
        onCloseAutoFocus={onCloseAutoFocus}
        className="w-[calc(100vw-2rem)] max-w-sm"
      >
        <DialogTitle>{t('documents.workspace.custom')}</DialogTitle>
        <Select
          aria-label={t('documents.columns.fields')}
          value={field.id}
          options={fields.map((cf) => ({ value: cf.id, label: cf.name }))}
          onValueChange={(id) => {
            setFieldId(id);
            setValue('');
          }}
        />
        <Select
          aria-label={t('documents.workspace.custom')}
          value={operator}
          options={[
            { value: 'eq', label: t('documents.workspace.equals') },
            { value: 'unassigned', label: t('documents.filters.unassigned') },
          ]}
          onValueChange={(op) => {
            setOperator(op === 'eq' ? 'eq' : 'unassigned');
          }}
        />
        {operator === 'eq' && <CustomValueInput field={field} value={value} onChange={setValue} />}
        <DialogFooter>
          <Button variant="ghost" onClick={onClose}>
            {t('documents.workspace.cancel')}
          </Button>
          <Button
            disabled={operator === 'eq' && !value.trim()}
            onClick={() => {
              onChange({
                ...filter,
                custom: [
                  ...filter.custom.filter((item) => item.field !== `custom:${field.id}`),
                  {
                    field: `custom:${field.id}`,
                    operator,
                    ...(operator === 'eq' ? { value: value.trim() } : {}),
                  },
                ],
              });
              onClose();
            }}
          >
            {t('documents.bulk.apply')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
