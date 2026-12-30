import type { TFunction } from 'i18next';
import type { CustomField } from './documentsApi';
import { LIST_OF, proposedName, type LabelNames } from './documentsModel';
import { formatDay, isDay } from '@/lib/day';

const CUSTOM_PREFIX = 'custom:';

/** How the detail names a field and a value to the operator. */
export interface DetailNames {
  readonly field: (field: string) => string;
  readonly value: (field: string, key: string) => string;
}

export function detailNames(
  names: LabelNames,
  customFields: readonly CustomField[],
  t: TFunction,
  language: string,
): DetailNames {
  const custom = (field: string) => customFields.find((cf) => `${CUSTOM_PREFIX}${cf.id}` === field);
  const fixed: Readonly<Record<string, string>> = {
    type: t('documents.columns.type'),
    counterparty: t('documents.columns.counterparty'),
    document_date: t('documents.detail.date'),
    tag: t('documents.detail.tag'),
    tags: t('documents.detail.tags'),
    note: t('documents.detail.note'),
  };
  return {
    // A field of the person's own that was deleted has no name left, and its key is not shown.
    field: (field) => fixed[field] ?? custom(field)?.name ?? t('documents.detail.goneField'),
    value: (field, key) => {
      const list = LIST_OF[field];
      if (list !== undefined) {
        const proposed = proposedName(key);
        if (proposed !== undefined) return t('documents.detail.proposed', { name: proposed });
        return names[list].get(key) ?? t('documents.detail.goneLabel');
      }
      if (field === 'document_date' || custom(field)?.data_type === 'date') {
        return isDay(key) ? formatDay(key, language) : key;
      }
      return key;
    },
  };
}
