import { useEffect, useRef } from 'react';

/** Runs `then` when `on` stops being true: an answer has ended, a card has been answered. */
export function useWhenOver(on: boolean, then: () => void) {
  const was = useRef(on);
  useEffect(() => {
    const before = was.current;
    was.current = on;
    if (before && !on) then();
  }, [on, then]);
}
