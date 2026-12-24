import { useCallback, useState } from 'react';

/** The bottom sheet the bar or the drawer opened; one at a time. */
export type ShellSheet = 'conversation' | 'more' | null;

/**
 * A sheet goes with its page, and gives way when `blocked`: a wide window, or a drawer taking
 * the screen. Dropped rather than hidden, so it cannot come back later.
 */
export function useShellSheet(
  page: string,
  blocked: boolean,
): [ShellSheet, (sheet: ShellSheet) => void] {
  const [held, setHeld] = useState<{ page: string; blocked: boolean; sheet: ShellSheet }>({
    page,
    blocked,
    sheet: null,
  });
  if (held.page !== page || held.blocked !== blocked) {
    const sheet = held.page === page && !blocked ? held.sheet : null;
    setHeld({ page, blocked, sheet });
  }
  const setSheet = useCallback((sheet: ShellSheet) => {
    setHeld((current) => ({ ...current, sheet }));
  }, []);
  return [blocked ? null : held.sheet, setSheet];
}
