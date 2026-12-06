import { useContext } from 'react';
import type { ICellProps } from '@svar-ui/react-grid';
import { useTranslation } from 'react-i18next';
import { PickContext } from './pickContext';
import { Checkbox } from '@/components/ui/checkbox';

/**
 * A row's box. SVAR's row listener is native and below React's root, so `stopPropagation` comes
 * too late: `data-action="ignore-click"` is the grid's own way to keep a click from selecting the
 * row, which would open the record (`delegateEvent` in `@svar-ui/lib-react`).
 */
export function PickCell({ row }: ICellProps) {
  const { t } = useTranslation();
  const state = useContext(PickContext);
  const id = String(row.id);
  const held = (row as { readonly name?: unknown }).name;
  const name = typeof held === 'string' ? held : '';
  return (
    <span className="grid h-full place-items-center" data-action="ignore-click">
      <Checkbox
        aria-label={t('crm.bulk.pick', { name })}
        checked={state?.picked.has(id) ?? false}
        onCheckedChange={(on) => {
          state?.onPick([{ id, name }], on === true);
        }}
      />
    </span>
  );
}

/** The header's box: the page's records, all picked or none. */
export function PickPageCell() {
  const { t } = useTranslation();
  const state = useContext(PickContext);
  const page = state?.page ?? [];
  const held = page.filter((record) => state?.picked.has(record.id)).length;
  const all = page.length > 0 && held === page.length;
  return (
    <span className="grid h-full place-items-center">
      <Checkbox
        aria-label={t('crm.bulk.pickPage')}
        checked={all ? true : held > 0 ? 'indeterminate' : false}
        onCheckedChange={() => {
          state?.onPick(page, !all);
        }}
      />
    </span>
  );
}
