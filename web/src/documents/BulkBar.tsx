import { Check, ChevronDown, Minus, Trash2, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { PageHeading } from '../shell/PageHeading';
import type { BulkPending, ValueState } from './bulkModel';
import type { CustomField, FilterField, Label } from './documentsApi';
import { BulkCustomFields } from './BulkCustomFields';
import { VirtualRows, type RowSlot } from './VirtualRows';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';

export interface BulkBarProps {
  readonly customFields: readonly CustomField[];
  readonly canClearCustom: boolean;
  readonly count: number;
  /** The filter's whole result, offered when the selection is a list of ids smaller than it. */
  readonly filterTotal: number | null;
  readonly onSelectFilter: () => void;
  readonly onClear: () => void;
  readonly canTrash: boolean;
  readonly onTrash: () => void;
  readonly lists: Readonly<Record<FilterField, readonly Label[]>>;
  readonly stateOf: (
    field: FilterField,
    id: string,
  ) => { readonly state: ValueState; readonly count: number };
  readonly pending: BulkPending;
  readonly onPendingChange: (pending: BulkPending) => void;
  readonly canApply: boolean;
  readonly onApply: () => void;
}

const FIELD_LABEL: Readonly<Record<FilterField, string>> = {
  type: 'documents.columns.type',
  counterparty: 'documents.columns.counterparty',
  tags: 'documents.columns.tags',
};

/**
 * What stands in the toolbar's place while selecting (mockup 2): how many are picked, each value with its three states
 * on the selection, Apply, which sends only what the operator touched, and the cross that leaves.
 */
export function BulkBar(props: BulkBarProps) {
  const { count, filterTotal, onSelectFilter, onClear, canApply, onApply } = props;
  const { canTrash, onTrash } = props;
  const { t } = useTranslation();
  return (
    <div
      role="toolbar"
      aria-label={t('documents.bulk.bar')}
      className="flex flex-wrap items-center gap-2 px-3 py-2"
    >
      <PageHeading className="px-1 font-display text-xl font-semibold" aria-live="polite">
        {t('documents.bulk.selected', { count })}
      </PageHeading>
      {filterTotal !== null && (
        <button
          type="button"
          className="min-h-[44px] px-1 text-sm text-info underline underline-offset-2 max-md:order-1"
          onClick={onSelectFilter}
        >
          {t('documents.bulk.selectAll', { count: filterTotal })}
        </button>
      )}
      {/* On a phone the actions are a row of their own, which scrolls as the filters do. */}
      <div className="scroll-rail order-last -m-1 flex w-full items-center gap-2 overflow-x-auto p-1 md:order-none md:ml-auto md:w-auto md:flex-wrap md:overflow-visible [&>*]:shrink-0">
        {(['counterparty', 'type', 'tags'] as const).map((field) => (
          <BulkFieldMenu key={field} field={field} {...props} />
        ))}
        <BulkCustomFields
          fields={props.customFields}
          pending={props.pending}
          onChange={props.onPendingChange}
          canClear={props.canClearCustom}
          disabled={count === 0}
        />
      </div>
      {/* Beside the cross, never inside the row that scrolls: they must be in sight. */}
      <Button
        type="button"
        size="sm"
        variant="ghost"
        className="text-danger max-md:ml-auto max-md:min-w-11"
        disabled={!canTrash}
        onClick={onTrash}
      >
        <Trash2 aria-hidden="true" />
        <span className="max-md:sr-only">{t('documents.workspace.delete')}</span>
      </Button>
      <Button type="button" size="sm" disabled={!canApply} onClick={onApply}>
        {t('documents.bulk.apply')}
      </Button>
      <Button
        type="button"
        size="icon"
        variant="ghost"
        data-leave-selection
        aria-label={t('documents.bulk.clearSelection')}
        onClick={onClear}
      >
        <X aria-hidden="true" />
      </Button>
    </div>
  );
}

function BulkFieldMenu({
  field,
  count,
  lists,
  stateOf,
  pending,
  onPendingChange,
}: BulkBarProps & { readonly field: FilterField }) {
  const { t } = useTranslation();
  const label = t(FIELD_LABEL[field]);
  const single = field !== 'tags';
  const target = single ? pending[field] : undefined;

  function stateText(state: ValueState, held: number): string {
    if (state === 'all') return t('documents.bulk.onAll');
    if (state === 'none') return t('documents.bulk.onNone');
    return t('documents.bulk.onSome', { count: held, total: count });
  }

  // The change a click makes: a single field takes the value on every document, or nothing; a tag
  // cycles through the changes its state allows, and back to untouched.
  function toggle(id: string, state: ValueState) {
    if (single) {
      onPendingChange({ ...pending, [field]: target === id ? undefined : id });
      return;
    }
    const current = pending.tags[id];
    const order: readonly ('add' | 'remove' | undefined)[] =
      state === 'none'
        ? [undefined, 'add']
        : state === 'all'
          ? [undefined, 'remove']
          : [undefined, 'add', 'remove'];
    const next = order[(order.indexOf(current) + 1) % order.length];
    const tags = Object.fromEntries(
      Object.entries({ ...pending.tags, [id]: next }).filter(
        (entry): entry is [string, 'add' | 'remove'] => entry[1] !== undefined,
      ),
    );
    onPendingChange({ ...pending, tags });
  }

  function change(id: string): string {
    if (single) {
      if (target === id) return t('documents.bulk.toAll');
      return target !== undefined && stateOf(field, id).state !== 'none'
        ? t('documents.bulk.toNone')
        : '';
    }
    const tag = pending.tags[id];
    return tag === 'add'
      ? t('documents.bulk.toAll')
      : tag === 'remove'
        ? t('documents.bulk.toNone')
        : '';
  }

  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button type="button" variant="outline" size="sm" aria-label={label} disabled={count === 0}>
          {label}
          <ChevronDown aria-hidden="true" data-icon="inline-end" />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        aria-label={t('documents.bulk.menu', { field: label, count })}
        align="end"
        className="flex w-96 max-w-[calc(100vw-2rem)] flex-col gap-1 p-3"
      >
        <VirtualRows
          items={single ? [...lists[field], null] : lists[field]}
          itemKey={(l) => l?.id ?? 'none'}
          renderRow={(l, slot) => {
            if (l === null)
              return (
                <BulkRow
                  {...slot}
                  name={t(
                    field === 'type' ? 'documents.bulk.noType' : 'documents.bulk.noCounterparty',
                  )}
                  state="none"
                  detail={target === null ? t('documents.bulk.toAll') : ''}
                  touched={target === null}
                  onClick={() => {
                    onPendingChange({ ...pending, [field]: target === null ? undefined : null });
                  }}
                />
              );
            const { state, count: held } = stateOf(field, l.id);
            return (
              <BulkRow
                {...slot}
                name={l.name}
                state={state}
                detail={`${stateText(state, held)} ${change(l.id)}`.trim()}
                touched={change(l.id) !== ''}
                onClick={() => {
                  toggle(l.id, state);
                }}
              />
            );
          }}
        />
        <p className="border-t border-border pt-2 text-xs text-text-muted">
          {t('documents.bulk.legend')}
        </p>
      </PopoverContent>
    </Popover>
  );
}

function BulkRow(
  props: RowSlot & {
    readonly name: string;
    readonly state: ValueState;
    readonly detail: string;
    readonly touched: boolean;
    readonly onClick: () => void;
  },
) {
  const { name, state, detail, touched, tabIndex, onClick } = props;
  return (
    <button
      type="button"
      tabIndex={tabIndex}
      onClick={onClick}
      className={`flex h-full w-full items-center gap-2 rounded-md px-1.5 text-left hover:bg-surface-3 ${
        touched ? 'bg-success/10' : ''
      }`}
    >
      <span aria-hidden="true" className="grid w-5 place-items-center">
        {state === 'all' ? (
          <Check className="size-4" />
        ) : state === 'some' ? (
          <Minus className="size-4" />
        ) : null}
      </span>
      <span title={name} className="flex-1 line-clamp-2 break-words leading-tight">
        {name}
      </span>
      <span
        className={`whitespace-nowrap text-xs ${touched ? 'font-semibold text-success' : 'text-text-muted'}`}
      >
        {detail}
      </span>
    </button>
  );
}
