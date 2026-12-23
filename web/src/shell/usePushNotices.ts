import { useEffect } from 'react';
import { useNavigate } from 'react-router';
import { keepPushSaved } from '../settings/notifications/pushDevice';

// Kept out of AppShell.tsx, which sits near the 600-line cap.

/** The path a tapped notification asks the open cockpit to show (web/pwa/push-worker.js). */
function pathOf(message: unknown): string | null {
  if (message === null || typeof message !== 'object') return null;
  const { type, path } = message as { readonly type?: unknown; readonly path?: unknown };
  return type === 'aura:open' && typeof path === 'string' ? path : null;
}

/** Renews this browser's notifications when the cockpit starts, and follows a tapped one into the
 * chat, whatever surface is open. */
export function usePushNotices(showChat: () => void) {
  const navigate = useNavigate();

  useEffect(() => {
    void keepPushSaved();
  }, []);

  useEffect(() => {
    if (!('serviceWorker' in navigator)) return undefined;
    const container = navigator.serviceWorker;
    const follow = (event: MessageEvent<unknown>) => {
      const path = pathOf(event.data);
      if (path === null) return;
      showChat();
      void navigate(path);
    };
    container.addEventListener('message', follow);
    return () => {
      container.removeEventListener('message', follow);
    };
  }, [navigate, showChat]);
}
