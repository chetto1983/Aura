import { useEffect, useState } from 'react';

/** How long a card or a line takes no answer once it opens. The answers of a line that opens land
 *  where the last ones were, or where the closed line was clicked: a double click would otherwise
 *  approve a call nobody has read. */
export const OPENING_PAUSE_MS = 600;

/** Whether the pause after the last of the openings counted is over. A new count is paused from its
 *  first render, with no frame in between. */
export function useOpeningPause(shown: number): boolean {
  const [over, setOver] = useState<number>();
  useEffect(() => {
    const timer = setTimeout(() => {
      setOver(shown);
    }, OPENING_PAUSE_MS);
    return () => {
      clearTimeout(timer);
    };
  }, [shown]);
  return over === shown;
}
