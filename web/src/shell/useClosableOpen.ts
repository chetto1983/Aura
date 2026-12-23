import { useCallback, useState } from 'react';
import { useCloseRequest } from './useCloseRequest';

/** The open state of a Radix layer, held by its caller or by itself, with Back as one more way
 *  to close it. */
export function useClosableOpen(
  open: boolean | undefined,
  defaultOpen: boolean | undefined,
  onOpenChange: ((open: boolean) => void) | undefined,
): readonly [boolean, (open: boolean) => void] {
  const [own, setOwn] = useState(defaultOpen ?? false);
  const shown = open ?? own;
  const change = useCallback(
    (next: boolean) => {
      setOwn(next);
      onOpenChange?.(next);
    },
    [onOpenChange],
  );
  useCloseRequest(shown, () => {
    change(false);
  });
  return [shown, change];
}
