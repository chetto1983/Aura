import { useEffect, useState } from 'react';
import { useWideView } from '../documents/useWideView';
import { DESKTOP_QUERY, PHONE_QUERY } from './mediaQueries';

export { DESKTOP_QUERY, PHONE_QUERY } from './mediaQueries';

export function usePhoneShell(): boolean {
  return !useWideView(PHONE_QUERY);
}

/** Wide enough for the chat and a panel side by side. */
export function useIsDesktop(): boolean {
  const [isDesktop, setIsDesktop] = useState<boolean>(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return true;
    return window.matchMedia(DESKTOP_QUERY).matches;
  });
  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const media = window.matchMedia(DESKTOP_QUERY);
    const onChange = () => {
      setIsDesktop(media.matches);
    };
    onChange();
    media.addEventListener('change', onChange);
    return () => {
      media.removeEventListener('change', onChange);
    };
  }, []);
  return isDesktop;
}
