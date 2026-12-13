import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type SyntheticEvent,
  type ReactNode,
} from 'react';
import { defaultRangeExtractor, useVirtualizer } from '@tanstack/react-virtual';

const ROW_HEIGHT = 44;
const MAX_HEIGHT = 288;
const OVERSCAN = 6;
const PAGE_STEP = Math.floor(MAX_HEIGHT / ROW_HEIGHT);

/** Every key that moves along the list, with how far it moves. */
const KEY_STEP: Readonly<Record<string, number>> = {
  ArrowDown: 1,
  ArrowUp: -1,
  PageDown: PAGE_STEP,
  PageUp: -PAGE_STEP,
  Home: -Infinity,
  End: Infinity,
};

/** What a row needs from its list: only one row of the list is a Tab stop. */
export interface RowSlot {
  readonly tabIndex: 0 | -1;
}

interface VirtualRowsProps<T> {
  readonly items: readonly T[];
  readonly itemKey: (item: T) => string;
  readonly renderRow: (item: T, slot: RowSlot) => ReactNode;
}

/**
 * A long list's menu body: only the rows in view are in the page, however long the list is. The
 * list is one Tab stop and the arrow keys, Home, End and the page keys walk it, scrolling to rows
 * that are not drawn; each row tells a screen reader its place and the list's size.
 */
export function VirtualRows<T>({ items, itemKey, renderRow }: VirtualRowsProps<T>) {
  const scroller = useRef<HTMLDivElement>(null);
  const [active, setActive] = useState(0);
  const wanted = useRef<number | null>(null);
  const last = items.length - 1;
  const current = Math.min(active, Math.max(last, 0));

  // The row that holds the Tab stop stays in the page even when it is scrolled out of view.
  const rangeExtractor = useCallback(
    (range: Parameters<typeof defaultRangeExtractor>[0]) => {
      const indexes = defaultRangeExtractor(range);
      if (range.count === 0 || indexes.includes(current)) return indexes;
      return [...indexes, current].sort((a, b) => a - b);
    },
    [current],
  );
  // The virtualizer's functions are not memoised by the compiler, which is what a scroll list needs.
  // oxlint-disable-next-line react/incompatible-library
  const virtualizer = useVirtualizer({
    count: items.length,
    getScrollElement: () => scroller.current,
    estimateSize: () => ROW_HEIGHT,
    overscan: OVERSCAN,
    initialRect: { width: 0, height: MAX_HEIGHT },
    rangeExtractor,
    // The casts below only satisfy noUncheckedIndexedAccess: every index asked for is in range.
    getItemKey: (index) => itemKey(items[index] as T),
  });

  useEffect(() => {
    if (wanted.current === null) return;
    const row = scroller.current?.querySelector(`[data-index="${String(wanted.current)}"]`);
    const control = row?.querySelector<HTMLElement>('button, input');
    if (!control) return;
    wanted.current = null;
    control.focus();
  });

  function onReach(event: SyntheticEvent<HTMLUListElement>) {
    if (!(event.target instanceof HTMLElement)) return;
    const index = event.target.closest('li')?.dataset.index;
    if (index !== undefined) setActive(Number(index));
  }

  function onKeyDown(event: KeyboardEvent<HTMLUListElement>) {
    const step = KEY_STEP[event.key];
    if (step === undefined || event.altKey || event.ctrlKey || event.metaKey) return;
    event.preventDefault();
    const next = Math.max(0, Math.min(last, current + step));
    wanted.current = next;
    setActive(next);
    virtualizer.scrollToIndex(next);
  }

  return (
    <div
      ref={scroller}
      className="overflow-y-auto"
      style={{ height: Math.min(items.length * ROW_HEIGHT, MAX_HEIGHT) }}
    >
      {/* The arrow keys walk the rows, which are the interactive elements; the list only listens.
          list-style: none makes Safari drop the list's semantics, and the posinset with them, so
          the role is not redundant. */}
      {/* oxlint-disable-next-line jsx-a11y/no-noninteractive-element-interactions */}
      <ul
        // oxlint-disable-next-line jsx-a11y/no-redundant-roles
        role="list"
        className="relative"
        style={{ height: virtualizer.getTotalSize() }}
        onKeyDown={onKeyDown}
        onFocus={onReach}
        onPointerDown={onReach}
      >
        {virtualizer.getVirtualItems().map((row) => {
          const item = items[row.index] as T;
          return (
            <li
              key={row.key}
              data-index={row.index}
              aria-posinset={row.index + 1}
              aria-setsize={items.length}
              className="absolute inset-x-0 top-0"
              style={{ height: ROW_HEIGHT, transform: `translateY(${String(row.start)}px)` }}
            >
              {renderRow(item, { tabIndex: row.index === current ? 0 : -1 })}
            </li>
          );
        })}
      </ul>
    </div>
  );
}
