import { useEffect } from 'react';
import { keepPushSaved } from '../settings/notifications/pushDevice';

/** The path a tapped notification asks the open cockpit to show (web/pwa/push-worker.js). */
function pathOf(message: unknown): string | null {
  if (message === null || typeof message !== 'object') return null;
  const { type, path } = message as { readonly type?: unknown; readonly path?: unknown };
  return type === 'aura:open' && typeof path === 'string' ? path : null;
}

/** Renews this browser's notifications when the cockpit starts, and hands a tapped one's address
 * to `open`, whatever page is shown. */
export function usePushNotices(open: (path: string) => void) {
  useEffect(() => {
    void keepPushSaved();
  }, []);

  useEffect(() => {
    if (!('serviceWorker' in navigator)) return undefined;
    const container = navigator.serviceWorker;
    const follow = (event: MessageEvent<unknown>) => {
      const path = pathOf(event.data);
      if (path !== null) open(path);
    };
    container.addEventListener('message', follow);
    return () => {
      container.removeEventListener('message', follow);
    };
  }, [open]);
}
