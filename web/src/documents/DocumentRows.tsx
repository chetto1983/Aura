import { useTranslation } from 'react-i18next';
import { DocumentCard } from './DocumentCard';
import type { DocumentRow } from './documentsApi';
import type { SelectionApi } from './documentsCellContext';
import type { LabelNames } from './documentsModel';
import { Checkbox } from '@/components/ui/checkbox';

/** The papers as pictures in a grid, or as a list with small pictures on a phone. */
export function DocumentRows({
  rows,
  names,
  shape,
  selecting,
  selection,
  onOpen,
}: {
  readonly rows: readonly DocumentRow[];
  readonly names: LabelNames;
  readonly shape: 'card' | 'row';
  readonly selecting: boolean;
  readonly selection: SelectionApi;
  readonly onOpen: (id: string) => void;
}) {
  const { t } = useTranslation();
  const picking = selecting && selection.pageState !== 'none';
  return (
    <div className="min-h-0 flex-1 overflow-y-auto px-3 pt-1 pb-3 [scrollbar-gutter:stable]">
      {selecting && (
        <label className="mb-2 flex min-h-[44px] items-center gap-2 text-sm">
          <Checkbox
            checked={
              selection.pageState === 'some' ? 'indeterminate' : selection.pageState === 'all'
            }
            onCheckedChange={selection.togglePage}
          />
          {t('documents.bulk.selectPage')}
        </label>
      )}
      <ul
        className={
          shape === 'card'
            ? // Never more than six in a row: a column is at least a sixth of it, less the five gaps.
              'grid grid-cols-[repeat(auto-fill,minmax(max(min(100%,11rem),calc((100%-4.375rem)/6)),1fr))] gap-3.5'
            : 'flex flex-col gap-2'
        }
      >
        {rows.map((row) => {
          const selected = selecting && selection.isSelected(row.id);
          return (
            <DocumentCard
              key={row.id}
              row={row}
              names={names}
              shape={shape}
              selecting={selecting}
              selected={selected}
              dimmed={picking && !selected}
              onToggle={() => {
                selection.toggle(row);
              }}
              onOpen={() => {
                onOpen(row.id);
              }}
            />
          );
        })}
      </ul>
    </div>
  );
}
