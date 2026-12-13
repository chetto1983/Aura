import { useCallback, useMemo } from 'react';
import { skipToken, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  fetchDocuments,
  type DocumentRow,
  type DocumentsFilter,
  type DocumentsPageRequest,
  type Facets,
} from './documentsApi';
import { useCapabilities } from '@/admin/useAdmin';

export interface LibraryPage {
  readonly rows: readonly DocumentRow[];
  readonly total: number;
  readonly facets: Facets;
  readonly isPending: boolean; // also while the filter's counts are missing
  readonly isError: boolean;
  /** recount reads the page and its counts again. */
  readonly recount: () => Promise<void>;
}

interface LibraryCounts {
  readonly total: number;
  readonly facets: Facets;
}

const NO_ROWS: readonly DocumentRow[] = [];
const NO_FACETS: Facets = {};

/**
 * useLibraryPage reads a page of the library and counts its filter once. The counts are their own
 * cache entry, written by the page's request and dropped with the page (gcTime 0): a request asks
 * the facets when that entry is missing or invalidated, and the rows alone otherwise. Every write
 * already invalidates ['documents', identity], so the next read after one counts again.
 */
export function useLibraryPage(
  filter: DocumentsFilter,
  request: DocumentsPageRequest,
): LibraryPage {
  const { identityId } = useCapabilities();
  const client = useQueryClient();
  const countsKey = useMemo(
    () => ['documents', identityId, 'counts', filter],
    [identityId, filter],
  );
  const counts = useQuery<LibraryCounts>({
    queryKey: countsKey,
    queryFn: skipToken,
    enabled: false,
    gcTime: 0,
  });
  const page = useQuery({
    queryKey: ['documents', identityId, filter, request],
    queryFn: async ({ signal }) => {
      const held = client.getQueryState(countsKey);
      const counted = held?.data !== undefined && !held.isInvalidated;
      const answer = await fetchDocuments(filter, request, counted ? 'none' : 'facets', signal);
      const { total, facets } = answer;
      if (total === undefined || facets === undefined) {
        if (!counted) throw new Error('the library answered without its counts');
        return answer.rows;
      }
      // A late answer for a filter the page has left finds no entry, and writes none.
      if (!signal.aborted && client.getQueryCache().find({ queryKey: countsKey, exact: true })) {
        client.setQueryData<LibraryCounts>(countsKey, { total, facets });
      }
      return answer.rows;
    },
    enabled: !!identityId,
  });
  const recount = useCallback(async () => {
    await client.invalidateQueries({ queryKey: ['documents', identityId] });
    const state = client.getQueryState(countsKey);
    if (state?.data === undefined || state.isInvalidated) {
      throw new Error('the library could not be counted');
    }
  }, [client, identityId, countsKey]);
  return {
    rows: page.data ?? NO_ROWS,
    total: counts.data?.total ?? 0,
    facets: counts.data?.facets ?? NO_FACETS,
    isPending: page.isPending || counts.data === undefined,
    isError: page.isError,
    recount,
  };
}
