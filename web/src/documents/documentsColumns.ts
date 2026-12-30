import type { TFunction } from 'i18next';
import type { IColumnConfig } from '@svar-ui/react-grid';
import type { CustomField } from './documentsApi';
import { CustomCell, DateCell, FieldCell, NameCell, StatusCell, TagsCell } from './DocumentsCells';
import { SelectCell, SelectPageCell } from './SelectionCells';

/**
 * The list's columns (mockup 1): the selection while selecting, the name, the fields, the custom fields the
 * operator switched on, the tags and the review state. On a wide view the name takes the room the
 * others leave, and never less than its own width: where the others overflow the view, as on a phone
 * or with several custom fields, the row scrolls sideways (measured: a 17 px name, 2026-10-18 on a
 * 390 px phone and 2026-12-30 with six fields at 1440 px). A width the operator dragged a column to
 * wins.
 */
/** The least the name is given: the grid takes a flexible column's width as its minimum. */
const NAME_WIDTH = 200;

/** The widths the operator dragged the columns to, by column id. */
export type ColumnWidths = Readonly<Record<string, number>>;

export function documentColumns(
  t: TFunction,
  customFields: readonly CustomField[],
  shownFields: readonly string[],
  wide: boolean,
  widths: ColumnWidths,
  selecting: boolean,
): IColumnConfig[] {
  // Every column but the selection is resizable, and keeps the width the operator gave it.
  const sized = (id: string, width: number) => ({ resize: true, width: widths[id] ?? width });
  const nameWidth = widths.file_name;
  const custom = customFields
    .filter((cf) => shownFields.includes(cf.id))
    .map((cf) => ({
      id: `custom:${cf.id}`,
      header: cf.name,
      ...sized(`custom:${cf.id}`, 150),
      cell: CustomCell,
    }));
  return [
    ...(selecting
      ? [{ id: 'select', header: [{ cell: SelectPageCell }], width: 52, cell: SelectCell }]
      : []),
    {
      id: 'file_name',
      header: t('documents.columns.name'),
      resize: true,
      ...(nameWidth !== undefined
        ? { width: nameWidth }
        : { width: NAME_WIDTH, ...(wide ? { flexgrow: 2 } : {}) }),
      sort: true,
      cell: NameCell,
    },
    { id: 'type', header: t('documents.columns.type'), ...sized('type', 170), cell: FieldCell },
    {
      id: 'counterparty',
      header: t('documents.columns.counterparty'),
      ...sized('counterparty', 200),
      cell: FieldCell,
    },
    {
      id: 'document_date',
      header: t('documents.columns.date'),
      ...sized('document_date', 160),
      sort: true,
      cell: DateCell,
    },
    ...custom,
    { id: 'tags', header: t('documents.columns.tags'), ...sized('tags', 200), cell: TagsCell },
    {
      id: 'status',
      header: t('documents.columns.status'),
      ...sized('status', 140),
      cell: StatusCell,
    },
  ];
}
