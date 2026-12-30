import { useQuery } from '@tanstack/react-query';
import { EMPTY_FILTER, fetchDocuments, fetchTotal, type DocumentsFilter } from './documentsApi';

/** How many papers to check the page shows over its list. */
const STRIP_SIZE = 8;

/** A column that mounts again a moment later does not count again; a write or the ingest does. */
const FRESH_MS = 5000;

/** useToCheck reads the newest papers to check and how many there are: the strip over the list and
 * the number in the side column are one request. */
export function useToCheck(identity: string, enabled = true) {
  return useQuery({
    queryKey: ['documents', identity, 'tocheck'],
    enabled: enabled && !!identity,
    queryFn: async ({ signal }) => {
      const { rows, total = 0 } = await fetchDocuments(
        { ...EMPTY_FILTER, inbox: true },
        { sort: '-indexed_at', offset: 0, limit: STRIP_SIZE },
        'total',
        signal,
      );
      return { rows, total };
    },
    // Every change invalidates it, so stale means changed: the strip does not show that answer.
    staleTime: Infinity,
    retry: false,
  });
}

/** useTotal counts what a filter admits, for a number beside a name. */
export function useTotal(identity: string, filter: DocumentsFilter, enabled: boolean) {
  return useQuery({
    queryKey: ['documents', identity, 'total', filter],
    enabled: enabled && !!identity,
    queryFn: ({ signal }) => fetchTotal(filter, signal),
    staleTime: FRESH_MS,
    retry: false,
  });
}
