import { useEffect, useState, type RefObject } from 'react';

/** Whether a change of height or order at area's top would move what the person is on: they are
 * further down the page, or the pointer, a finger or the focus is at or below it. */
function engaged(area: HTMLElement): boolean {
  const scrolled = (area.closest('[data-page-scroll]')?.scrollTop ?? 0) > 0;
  const hovering =
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(hover: hover)').matches &&
    area.matches(':hover');
  return scrolled || hovering || area.matches(':active') || area.contains(document.activeElement);
}

/** useHeld gives the first value it gets, and each later one only once showing it moves nothing
 * under the person. area is what would move: the block that starts with what shows the value. */
export function useHeld<T>(
  latest: T | undefined,
  area: RefObject<HTMLElement | null>,
): T | undefined {
  const [held, setHeld] = useState(latest);
  if (held === undefined && latest !== undefined) setHeld(latest);
  useEffect(() => {
    const block = area.current;
    if (latest === undefined || !block) return;
    const scroller = block.closest('[data-page-scroll]');
    let timer: number | undefined;
    // After the event, when the focus and the pointer are where they went.
    const later = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        if (!engaged(block)) setHeld(() => latest);
      });
    };
    const left = ['pointerleave', 'pointerup', 'pointercancel', 'focusout'];
    left.forEach((type) => {
      block.addEventListener(type, later);
    });
    scroller?.addEventListener('scroll', later);
    later();
    return () => {
      window.clearTimeout(timer);
      left.forEach((type) => {
        block.removeEventListener(type, later);
      });
      scroller?.removeEventListener('scroll', later);
    };
  }, [latest, area]);
  return held ?? latest;
}
