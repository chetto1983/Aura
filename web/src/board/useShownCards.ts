import { useCallback, useSyncExternalStore } from 'react';
import type { KanbanInstanceApi } from '@svar-ui/react-kanban';

interface ViewData {
  readonly columns: readonly { readonly cards: readonly unknown[] }[];
}

/** How many cards the widget shows, or null before it starts. The widget is asked because only it
 * knows: the server's cards are not read again after a successful add or delete, and the filters
 * are the widget's. Its state is typed any; viewData is what its own layouts draw from. */
export function useShownCards(api: KanbanInstanceApi | null): number | null {
  const subscribe = useCallback(
    (changed: () => void) => {
      if (api === null) return () => undefined;
      const { viewData } = api.getReactiveState() as {
        viewData: { subscribe: (listener: () => void) => () => void };
      };
      return viewData.subscribe(changed);
    },
    [api],
  );
  return useSyncExternalStore(subscribe, () => {
    if (api === null) return null;
    const { viewData } = api.getState() as { viewData: ViewData };
    return viewData.columns.reduce((count, column) => count + column.cards.length, 0);
  });
}
