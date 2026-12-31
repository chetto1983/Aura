import { useCallback, useEffect, useRef, useState, type RefCallback } from 'react';
import type { ViewSize } from './useBrowserLive';
import { isTypingTarget } from '@/lib/shortcuts';

/** A size is asked for once the space has stopped changing for this long. */
const SETTLE_MS = 150;

// What the server accepts (internal/agui/browser_view.go).
const MIN_WIDTH = 320;
const MIN_HEIGHT = 240;
const MAX = 1280;

interface Box {
  readonly width: number;
  readonly height: number;
}

function between(low: number, value: number, high: number): number {
  return Math.min(Math.max(low, value), high);
}

/**
 * The page's size for a space: the space's own, in whole pixels. Past the bounds it is the nearest
 * width there is and the height that keeps the shape, since the picture is drawn to the space's
 * width. Rounded down: a picture taller than its space gets a scroll bar, which takes width.
 */
export function pageSize(space: Box): Box {
  const width = between(MIN_WIDTH, Math.round(space.width), MAX);
  const height = Math.floor((space.height * width) / space.width);
  return { width, height: between(MIN_HEIGHT, height, MAX) };
}

/**
 * On a touch screen the layout shrinks while the keyboard is up (`interactive-widget` in
 * index.html): the same width, less height, and a field with the focus.
 */
function keyboardTook(from: Box, to: Box): boolean {
  return (
    Math.round(to.width) === Math.round(from.width) &&
    to.height < from.height &&
    isTypingTarget(document.activeElement)
  );
}

/**
 * Asks for the page to be as large as the space it is shown in for as long as `wanted`, and gives
 * it its own size back when that ends. Returns the ref of the space, what is in sight of it now, and
 * the height the stage keeps: the keyboard lies over the page and takes none of it away.
 */
export function useViewSize({
  live,
  wanted,
  touch,
  resize,
}: {
  readonly live: boolean;
  readonly wanted: boolean;
  readonly touch: boolean;
  readonly resize: (size: ViewSize | null, done?: (accepted: boolean) => void) => void;
}): {
  readonly space: RefCallback<HTMLElement>;
  readonly seen: Box | null;
  readonly height: number | undefined;
} {
  const [seen, setSeen] = useState<Box | null>(null);
  const [box, setBox] = useState<Box | null>(null);
  const space = useCallback(
    (node: HTMLElement | null) => {
      if (node === null) return undefined;
      let settle: ReturnType<typeof setTimeout> | undefined;
      const observer = new ResizeObserver((entries) => {
        clearTimeout(settle);
        const rect = entries.at(-1)?.contentRect;
        if (rect === undefined || rect.width <= 0 || rect.height <= 0) return;
        const next = { width: rect.width, height: rect.height };
        setSeen(next);
        settle = setTimeout(() => {
          setBox((now) => (touch && now !== null && keyboardTook(now, next) ? now : next));
        }, SETTLE_MS);
      });
      observer.observe(node);
      return () => {
        clearTimeout(settle);
        observer.disconnect();
      };
    },
    [touch],
  );

  /** What the open stream was last asked for, 'own' being the page's own size. */
  const asked = useRef<Box | 'own' | null>(null);
  // A size nobody confirmed may have arrived all the same: it is asked for again when the space
  // next changes, and it is still one to give back.
  const unsure = useRef(false);
  useEffect(() => {
    if (!live) {
      asked.current = null;
      return;
    }
    if (!wanted) {
      // Also when it opens: a phone's view that this one replaced left the page at its size.
      if (asked.current !== 'own') resize(null);
      asked.current = 'own';
      return;
    }
    if (box === null) return;
    const size = pageSize(box);
    const last = asked.current === 'own' ? null : asked.current;
    const same = last?.width === size.width && last.height === size.height;
    if (same && !unsure.current) return;
    asked.current = size;
    unsure.current = false;
    resize({ ...size, touch }, (accepted) => {
      if (asked.current === size) unsure.current = !accepted;
    });
  }, [box, live, resize, touch, wanted]);

  return { space, seen, height: box?.height };
}
