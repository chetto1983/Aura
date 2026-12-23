import { useCallback, useEffect, useRef } from 'react';

// A sheet closes on a downward drag past a part of its height, or on a quick flick. Raw,
// non-passive listeners, as useEdgeSwipe's: a claimed drag must not scroll the page too.

const ARM_TRAVEL = 10; // px before the direction is judged
const CLOSE_PART = 0.35; // of the sheet's height
const FLICK_VELOCITY = 0.3; // px/ms over the last move
const FIELDS = 'input, textarea, [contenteditable]';

interface Drag {
  /** The finger that started it; any other is ignored. */
  readonly finger: number | undefined;
  readonly startX: number;
  readonly startY: number;
  locked: boolean;
  lastY: number;
  lastT: number;
  prevY: number;
  prevT: number;
}

/** The finger may move scrolled content back to its top; only from there does it move the sheet. */
function canDrag(target: Element, panel: Element): boolean {
  if (target.closest('[data-sheet-handle]') !== null) return true;
  if (target.closest(FIELDS) !== null) return false;
  for (let node: Element | null = target; node !== null && node !== panel;) {
    if (node.scrollTop > 0) return false;
    node = node.parentElement;
  }
  return true;
}

function ownTouch(touches: TouchList, drag: Drag): Touch | undefined {
  return Array.from(touches).find((touch) => touch.identifier === drag.finger);
}

export function useSheetDrag(
  enabled: boolean,
  onDismiss: () => void,
): (node: HTMLElement | null) => void {
  const dismiss = useRef(onDismiss);
  useEffect(() => {
    dismiss.current = onDismiss;
  });
  const drag = useRef<Drag | null>(null);
  const detach = useRef<(() => void) | null>(null);

  return useCallback(
    (node: HTMLElement | null) => {
      detach.current?.();
      detach.current = null;
      drag.current = null;
      if (node === null || !enabled) return;

      const start = (event: TouchEvent) => {
        const point = event.touches[0];
        const target = event.target;
        if (event.touches.length > 1 || point === undefined) return;
        if (!(target instanceof Element) || !canDrag(target, node)) return;
        const now = Date.now();
        drag.current = {
          finger: point.identifier,
          startX: point.clientX,
          startY: point.clientY,
          locked: false,
          lastY: point.clientY,
          lastT: now,
          prevY: point.clientY,
          prevT: now,
        };
      };
      const move = (event: TouchEvent) => {
        const current = drag.current;
        const point = current === null ? undefined : ownTouch(event.touches, current);
        if (current === null || point === undefined) return;
        const dx = point.clientX - current.startX;
        const dy = point.clientY - current.startY;
        current.prevY = current.lastY;
        current.prevT = current.lastT;
        current.lastY = point.clientY;
        current.lastT = Date.now();
        if (!current.locked) {
          if (Math.hypot(dx, dy) < ARM_TRAVEL) return;
          if (dy <= Math.abs(dx)) {
            drag.current = null;
            return;
          }
          current.locked = true;
        }
        if (event.cancelable) event.preventDefault();
      };
      const end = (event: TouchEvent) => {
        const current = drag.current;
        if (current === null || ownTouch(event.changedTouches, current) === undefined) return;
        drag.current = null;
        if (!current.locked) return;
        const travel = current.lastY - current.startY;
        const time = current.lastT - current.prevT;
        const velocity = time > 0 ? (current.lastY - current.prevY) / time : 0;
        if (travel > node.offsetHeight * CLOSE_PART || velocity > FLICK_VELOCITY) dismiss.current();
      };
      const cancel = (event: TouchEvent) => {
        const current = drag.current;
        if (current !== null && ownTouch(event.changedTouches, current) !== undefined) {
          drag.current = null;
        }
      };

      const options: AddEventListenerOptions = { passive: false };
      node.addEventListener('touchstart', start, options);
      node.addEventListener('touchmove', move, options);
      node.addEventListener('touchend', end, options);
      node.addEventListener('touchcancel', cancel, options);
      detach.current = () => {
        node.removeEventListener('touchstart', start);
        node.removeEventListener('touchmove', move);
        node.removeEventListener('touchend', end);
        node.removeEventListener('touchcancel', cancel);
      };
    },
    [enabled],
  );
}
