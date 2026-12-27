import { useEffect } from 'react';
import { HttpError } from '../api/json';
import { pingInUse } from '../settings/notifications/pushApi';

const PING_EVERY_MS = 60_000;
/** How long a touch counts, here and on the server (internal/push/presence.go). */
const TOUCH_COUNTS_MS = 120_000;
/** A wheel is how a page is read on a computer; a moving pointer can be a knocked desk. */
const TOUCHES = ['pointerdown', 'keydown', 'wheel'] as const;

/** Tells the server that its person is using this page, so that their phone is not told of what they
 * can see here: at the first touch, then at most once a minute. A touch within that minute is told at
 * its end. A page nobody touches, or that is not in front, tells nothing. */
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
      pingInUse().catch((error: unknown) => {
        // This server sends no notices. Any other failure is tried again at a later touch.
        if (error instanceof HttpError && error.status === 503) stop();
      });
    };
    const touch = () => {
      touchedAt = Date.now();
      if (next !== undefined) return;
      const wait = pingedAt + PING_EVERY_MS - touchedAt;
      if (wait <= 0) ping();
      else next = setTimeout(ping, wait);
    };
    const stop = () => {
      clearTimeout(next);
      for (const type of TOUCHES) window.removeEventListener(type, touch, true);
    };

    // In the capture phase, so that a surface that keeps its keys to itself still counts.
    for (const type of TOUCHES) {
      window.addEventListener(type, touch, { capture: true, passive: true });
    }
    return stop;
  }, []);
}
