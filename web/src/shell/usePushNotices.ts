import { useEffect } from 'react';
import { keepPushSaved } from '../settings/notifications/pushDevice';

/** The path a tapped notification asks the open cockpit to show (web/pwa/push-worker.js). */
function pathOf(message: unknown): string | null {
  if (message === null || typeof message !== 'object') return null;
  const { type, path } = message as { readonly type?: unknown; readonly path?: unknown };
  return type === 'aura:open' && typeof path === 'string' ? path : null;
}

/** Whether the mail client's own worker says that one of its notifications was tapped, when it has
 * moved its frame already (assets/js/sw.js in the Gofer fork). */
function isMailNotice(message: unknown): boolean {
  if (message === null || typeof message !== 'object') return false;
  return (message as { readonly type?: unknown }).type === 'gofer:notification';
}

/** Renews this browser's notifications when the cockpit starts, hands a tapped one's address to
 * `open`, whatever page is shown, and calls `openMail` for one of the mail client's. */
export function usePushNotices(open: (path: string) => void, openMail: () => void) {
  useEffect(() => {
    void keepPushSaved();
  }, []);

  useEffect(() => {
    if (!('serviceWorker' in navigator)) return undefined;
    const container = navigator.serviceWorker;
    const follow = (event: MessageEvent<unknown>) => {
      const path = pathOf(event.data);
      if (path !== null) open(path);
      else if (isMailNotice(event.data)) openMail();
    };
    container.addEventListener('message', follow);
    return () => {
      container.removeEventListener('message', follow);
    };
  }, [open, openMail]);
}
