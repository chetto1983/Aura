import { useCallback, useEffect, useRef, useState } from 'react';

export type ResizeAxis = 'horizontal' | 'vertical';

// useColumnResize — the drag-to-resize behind every CSS-grid track that is NOT a chat panel:
// the governance boards' master list, the SectionRail sidebar, the graph's filters column
// (horizontal) and the graph's selected-path pane under the canvas (vertical).
//
// The chat rail uses react-resizable-panels, which is the right tool when panels must
// negotiate space between three siblings. These columns have a second regime: below `lg` the
// board detail becomes a fixed bottom sheet and the rail becomes a horizontal strip. A panel
// group cannot be either, and swapping trees at the breakpoint remounts the subtree. So the
// column stays a CSS track and this hook only moves the number: no wrapper, no remount, and
// the mobile layout is untouched because the track is inert there.
//
// The size is measured from the origin element's OWN edge, never from the viewport's: a
// horizontal track from its left edge, a vertical (bottom) track from its bottom edge, so
// dragging up grows it. A track with anything before it (a rail, a gutter) would otherwise
// jump by that offset on the first pointer move. It is persisted per browser and clamped on
// read, so a stored value from a bigger monitor cannot leave the pane beside it a sliver.

export interface ColumnResizeOptions<T extends HTMLElement> {
  /**
   * The element whose left (horizontal) or bottom (vertical) edge the size is measured from.
   * The caller owns it: a ref handed BACK through a hook result travels through render, which
   * is what `react-hooks/refs` forbids.
   */
  readonly originRef: React.RefObject<T | null>;
  /** localStorage key — one per track, or two tracks would share a size. */
  readonly storageKey: string;
  readonly defaultSize: number;
  readonly min: number;
  readonly max: number;
  readonly axis?: ResizeAxis;
}

/** What the drag handle needs — element-type-free, so one handle serves every column. */
export interface ColumnResizeControl {
  /** Current width (horizontal) or height (vertical) in px, for the CSS track. */
  readonly size: number;
  readonly min: number;
  readonly max: number;
  readonly axis: ResizeAxis;
  /** Pointer-down on the handle starts the drag. */
  readonly onPointerDown: (event: React.PointerEvent<HTMLElement>) => void;
  /** Arrow keys nudge, Home/End jump to the bounds — the handle is a real control. */
  readonly onKeyDown: (event: React.KeyboardEvent<HTMLElement>) => void;
}

export function useColumnResize<T extends HTMLElement>({
  originRef,
  storageKey,
  defaultSize,
  min,
  max,
  axis = 'horizontal',
}: ColumnResizeOptions<T>): ColumnResizeControl {
  const clamp = useCallback(
    (px: number) => Math.min(max, Math.max(min, Math.round(px))),
    [max, min],
  );

  const [size, setSize] = useState<number>(() => {
    try {
      const raw = localStorage.getItem(storageKey);
      if (raw === null) {
        return defaultSize;
      }
      const parsed = Number(raw);
      return Number.isFinite(parsed) ? clamp(parsed) : defaultSize;
    } catch {
      return defaultSize;
    }
  });

  const dragging = useRef(false);
  // The live size, so pointer-up can persist the last dragged value without reaching for it
  // through a setState updater (which React would double-invoke in strict mode).
  const sizeRef = useRef(size);

  const persist = useCallback(
    (next: number) => {
      try {
        localStorage.setItem(storageKey, String(next));
      } catch {
        // Storage is optional; the live size still applies for this session.
      }
    },
    [storageKey],
  );

  const apply = useCallback((next: number) => {
    sizeRef.current = next;
    setSize(next);
  }, []);

  // The move/up listeners live on the document, not the handle: a fast drag outruns a 6px
  // target, and a handle that stops resizing the moment the pointer leaves it feels broken.
  useEffect(() => {
    function onMove(event: PointerEvent) {
      if (!dragging.current) {
        return;
      }
      event.preventDefault();
      const origin = originRef.current?.getBoundingClientRect();
      const size =
        axis === 'horizontal'
          ? event.clientX - (origin?.left ?? 0)
          : (origin?.bottom ?? 0) - event.clientY;
      apply(clamp(size));
    }
    function onUp() {
      if (!dragging.current) {
        return;
      }
      dragging.current = false;
      document.body.style.cursor = '';
      document.body.style.userSelect = '';
      persist(sizeRef.current);
    }
    document.addEventListener('pointermove', onMove);
    document.addEventListener('pointerup', onUp);
    document.addEventListener('pointercancel', onUp);
    return () => {
      document.removeEventListener('pointermove', onMove);
      document.removeEventListener('pointerup', onUp);
      document.removeEventListener('pointercancel', onUp);
    };
  }, [apply, axis, clamp, originRef, persist]);

  const onPointerDown = useCallback(
    (event: React.PointerEvent<HTMLElement>) => {
      event.preventDefault();
      dragging.current = true;
      document.body.style.cursor = axis === 'horizontal' ? 'col-resize' : 'row-resize';
      document.body.style.userSelect = 'none';
    },
    [axis],
  );

  const onKeyDown = useCallback(
    (event: React.KeyboardEvent<HTMLElement>) => {
      const step = event.shiftKey ? 48 : 16;
      const directionalKeys =
        axis === 'horizontal'
          ? {
              ArrowLeft: () => sizeRef.current - step,
              ArrowRight: () => sizeRef.current + step,
            }
          : {
              ArrowDown: () => sizeRef.current - step,
              ArrowUp: () => sizeRef.current + step,
            };
      const keyActions: Record<string, () => number> = {
        ...directionalKeys,
        Home: () => min,
        End: () => max,
      };
      const next = keyActions[event.key];
      if (next === undefined) {
        return;
      }
      event.preventDefault();
      const value = clamp(next());
      apply(value);
      persist(value);
    },
    [apply, axis, clamp, max, min, persist],
  );

  return { size, min, max, axis, onPointerDown, onKeyDown };
}
