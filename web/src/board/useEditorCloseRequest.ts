import { useCallback, useSyncExternalStore } from 'react';
import type { KanbanInstanceApi } from '@svar-ui/react-kanban';
import { useWideView } from '@/documents/useWideView';
import { useCloseRequest } from '@/shell/useCloseRequest';

/** On a phone the card editor covers the board: the system's Back closes it, as its X does. */
export function useEditorCloseRequest(api: KanbanInstanceApi | null) {
  const covers = !useWideView();
  const subscribe = useCallback(
    (changed: () => void) => {
      if (api === null) return () => undefined;
      const { editorData } = api.getReactiveState() as {
        editorData: { subscribe: (listener: () => void) => () => void };
      };
      return editorData.subscribe(changed);
    },
    [api],
  );
  const open = useSyncExternalStore(subscribe, () => {
    if (api === null) return false;
    const { editorData } = api.getState() as { editorData?: object | null };
    return editorData != null;
  });
  useCloseRequest(covers && open, () => {
    void api?.exec('select-card', { id: null });
  });
}
