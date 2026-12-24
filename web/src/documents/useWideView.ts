import { useCallback, useSyncExternalStore } from 'react';
import { PHONE_QUERY } from '../shell/mediaQueries';

function subscribe(media: string, onChange: () => void): () => void {
  if (typeof window.matchMedia !== 'function') return () => undefined;
  const query = window.matchMedia(media);
  query.addEventListener('change', onChange);
  return () => {
    query.removeEventListener('change', onChange);
  };
}

function isWide(media: string): boolean {
  return typeof window.matchMedia !== 'function' || !window.matchMedia(media).matches;
}

/** useWideView reports a view wide enough for the list's name column to take the room left: on
 * a phone the list's fixed columns alone overflow it (measured 2026-10-18: 17px on a 390px one). */
export function useWideView(media = PHONE_QUERY): boolean {
  const listen = useCallback((change: () => void) => subscribe(media, change), [media]);
  const snapshot = useCallback(() => isWide(media), [media]);
  return useSyncExternalStore(listen, snapshot);
}
