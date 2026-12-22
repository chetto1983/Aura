import { useEffect, useState } from 'react';

/** How long a card or a line that opened by itself takes no answer. A double click 80 to 200 ms
 *  apart otherwise approves two calls: the server answers in 5 ms, and the next Approve lands
 *  under the pointer. */
export const OPENING_PAUSE_MS = 600;

/** Whether the pause after the given opening is over. A new count is paused from its first
 *  render, with no frame in between. */
export function useOpeningPause(opened: number): boolean {
  const [over, setOver] = useState<number>();
  useEffect(() => {
    const timer = setTimeout(() => {
      setOver(opened);
    }, OPENING_PAUSE_MS);
    return () => {
      clearTimeout(timer);
    };
  }, [opened]);
  return over === opened;
}
