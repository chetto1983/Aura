import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useSearchParams } from 'react-router';
import { useTranslation } from 'react-i18next';
import { fetchNeighbors, type DocumentNeighbors } from './documentNeighbors';
import { listKey, readDocumentQuery } from './documentRoute';
import { withoutMoved } from './movedAway';
import { fetchTotal } from './documentsApi';
import { useSavedViews } from './useDocumentWorkspace';

interface Place extends DocumentNeighbors {
  readonly total?: number | undefined;
}

/** usePlace is where a document stands in the list its address names, how many that list holds, and
 * the documents beside it, all as the list is now. */
export function usePlace(id: string, identity: string) {
  const client = useQueryClient();
  const search = useSearchParams()[0].toString();
  const queryKey = ['documents', identity, 'neighbors', id, search];
  return useQuery({
    queryKey,
    queryFn: async ({ signal }): Promise<Place> => {
      const query = readDocumentQuery(search);
      const [found, total] = await Promise.all([
        fetchNeighbors(id, query, signal),
        // The number is a word beside a name: without it the steps still work.
        fetchTotal(query.filter, signal)
          .then((all) => withoutMoved(client, identity, query.filter, { total: all }, signal))
          .then((answer) => answer.total)
          .catch(() => undefined),
      ]);
      // A change can take the paper off its own list: the way on is the one it had there.
      const held = client.getQueryData<Place>(queryKey);
      if (found.position === undefined && held) return { previous: held.previous, next: held.next };
      return { ...found, total };
    },
  });
}

/** useListName is the name of the list a document was opened from: a saved view's own, "Da
 * controllare" or "Tutti". */
export function useListName(identity: string): string {
  const { t } = useTranslation();
  const [params] = useSearchParams();
  const inbox = params.get('from') === '/documents/inbox' || params.get('inbox') === 'true';
  const list = listKey(params.toString());
  const views = useSavedViews(identity).data ?? [];
  // A view of the whole list differs only in how it shows it: the list keeps its name.
  const whole = list === listKey(inbox ? 'inbox=true' : '');
  const view = whole ? undefined : views.find((item) => listKey(item.query) === list);
  if (view) return view.name;
  return t(`documents.workspace.${inbox ? 'inbox' : 'library'}`);
}
