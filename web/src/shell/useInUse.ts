import { useEffect } from 'react';
import { endInUse, pingInUse, sendsNoNotices } from '../settings/notifications/pushApi';

const PING_EVERY_MS = 60_000;
/** How long a touch counts, here and on the server (internal/push/presence.go). */
const TOUCH_COUNTS_MS = 120_000;
/** A wheel is how a page is read on a computer; a moving pointer can be a knocked desk. */
const TOUCHES = ['pointerdown', 'keydown', 'wheel'] as const;
const LEAVE = 'aura:leave-in-use';

/** Ends this page's "in use", as hiding it does; the next touch counts again. For a sign-out, which
 * leaves the cockpit with the page still in front. */
export function leaveInUse(): void {
  window.dispatchEvent(new Event(LEAVE));
}

/** Tells the server that its person is using this page, so that their phone is not told of a task that
 * finished or failed; a reminder always is. It tells it at the first touch, then at most once a
 * minute. A touch within that minute is told at its end. A page nobody touches, or that is not in
 * front, tells nothing. One that is hidden or closed says so at once: a task that ends a moment later
 * belongs on the phone. */
export function useInUse() {
  useEffect(() => {
    let pingedAt = -Infinity;
    let touchedAt = -Infinity;
    let next: ReturnType<typeof setTimeout> | undefined;

    const ping = () => {
      next = undefined;
      // A computer that slept wakes with its timers due.
      const touched = Date.now() - touchedAt < TOUCH_COUNTS_MS;
      if (!touched || document.visibilityState !== 'visible' || !document.hasFocus()) return;
      pingedAt = Date.now();
      pingInUse().then(
        () => {
          // It was on its way when the page went, and may have arrived after the goodbye.
          if (document.visibilityState === 'hidden') sayGoodbye();
        },
        (error: unknown) => {
          // Any other failure is tried again at a later touch.
          if (sendsNoNotices(error)) stop();
        },
      );
    };
    const touch = () => {
      touchedAt = Date.now();
      if (next !== undefined) return;
      const wait = pingedAt + PING_EVERY_MS - touchedAt;
      if (wait <= 0) ping();
      else next = setTimeout(ping, wait);
    };
    const sayGoodbye = () => {
      // One that is lost leaves the ping to end by itself.
      endInUse().catch(() => undefined);
    };
    const leave = () => {
      clearTimeout(next);
      next = undefined;
      const counted = Date.now() - pingedAt < TOUCH_COUNTS_MS;
      pingedAt = -Infinity;
      if (counted) sayGoodbye();
    };
    const hide = () => {
      if (document.visibilityState === 'hidden') leave();
    };
    const stop = () => {
      clearTimeout(next);
      document.removeEventListener('visibilitychange', hide);
      window.removeEventListener('pagehide', leave);
      window.removeEventListener(LEAVE, leave);
      for (const type of TOUCHES) window.removeEventListener(type, touch, true);
    };

    document.addEventListener('visibilitychange', hide);
    window.addEventListener('pagehide', leave);
    window.addEventListener(LEAVE, leave);
    // In the capture phase, so that a surface that keeps its keys to itself still counts.
    for (const type of TOUCHES) {
      window.addEventListener(type, touch, { capture: true, passive: true });
    }
    return stop;
  }, []);
}
