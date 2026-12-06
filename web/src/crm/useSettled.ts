import { useEffect, useState } from 'react';

/** How long typing must pause before a search runs. */
export const SEARCH_DELAY_MS = 250;

/** The text once typing has paused for SEARCH_DELAY_MS: a search per pause, not per key. */
export function useSettled(text: string): string {
  const [settled, setSettled] = useState(text);
  useEffect(() => {
    const timer = setTimeout(() => {
      setSettled(text);
    }, SEARCH_DELAY_MS);
    return () => {
      clearTimeout(timer);
    };
  }, [text]);
  return settled;
}
