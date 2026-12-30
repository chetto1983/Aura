import { useLayoutEffect, useState, type RefObject } from 'react';

/** Whether a change of height or order at area's top would move what the person is on: they are
 * further down the page, or the pointer, a finger or the focus is at or below it. A pointer resting
 * on a page that has shown nothing yet is on nothing: seen says whether something is there. */
function engaged(area: HTMLElement, seen: boolean): boolean {
  const scrolled = (area.closest('[data-page-scroll]')?.scrollTop ?? 0) > 0;
  const hovering =
    seen &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(hover: hover)').matches &&
    area.matches(':hover');
  return scrolled || hovering || area.matches(':active') || area.contains(document.activeElement);
}

/** useHeld gives each value only once showing it moves nothing under the person; area is what would
 * move: the block that starts with what shows the value. A value there when the page is drawn is
 * shown with it. decided says the first one has been shown or held back. */
export function useHeld<T>(latest: T | undefined, area: RefObject<HTMLElement | null>) {
  const [state, setState] = useState(() => ({ decided: latest !== undefined, value: latest }));
  useLayoutEffect(() => {
    const block = area.current;
    if (latest === undefined || !block) return;
    const take = () => {
      setState((current) => {
        const value = engaged(block, current.decided) ? current.value : latest;
        return current.decided && current.value === value ? current : { decided: true, value };
      });
    };
    take();
    let timer: number | undefined;
    // After the event, when the focus and the pointer are where they went.
    const later = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(take);
    };
    const scroller = block.closest('[data-page-scroll]');
    const left = ['pointerleave', 'pointerup', 'pointercancel', 'focusout'];
    left.forEach((type) => {
      block.addEventListener(type, later);
    });
    scroller?.addEventListener('scroll', later);
    return () => {
      window.clearTimeout(timer);
      left.forEach((type) => {
        block.removeEventListener(type, later);
      });
      scroller?.removeEventListener('scroll', later);
    };
  }, [latest, area]);
  return state;
}
