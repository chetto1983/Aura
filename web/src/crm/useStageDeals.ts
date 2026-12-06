import { createContext, useCallback, useMemo, useState } from 'react';
import {
  useQueries,
  useQueryClient,
  type QueryClient,
  type UseQueryResult,
} from '@tanstack/react-query';
import { fetchCRMList, type CRMFilter, type CRMPage, type CRMRecord } from './crmApi';
import { NO_STAGE } from './crmModel';

/** Where a column's reading stands: its sentinel asks for more only while hasMore and not
 * loading, and a failed page waits for a retry. A page on its first read counts as more to come,
 * so the column's end stays and says it is loading. */
export interface StagePaging {
  readonly hasMore: boolean;
  readonly loading: boolean;
  readonly failed: boolean;
}

export interface StageDeals {
  /** Every loaded deal once, in its stage's order. */
  readonly records: readonly CRMRecord[];
  readonly paging: Readonly<Record<string, StagePaging>>;
  /** No stage has a page yet, and one is on its way: a retried stage keeps the board. */
  readonly pending: boolean;
  /** Every stage's first page failed: the CRM is not there at all. */
  readonly error: unknown;
}

/** A column with no card stays while its read failed or is on its first read: its end is where
 * the retry, then the loading, is. */
export function keepsColumn(paging: StagePaging | undefined): boolean {
  return paging !== undefined && (paging.failed || (paging.hasMore && paging.loading));
}

/** One stage's deals, by the option's id (Relaticle takes it as well as the label, and it does
 * not change with the language), or those without a stage. */
export function stageFilter(stage: string): CRMFilter {
  return { custom_fields: { stage: stage === NO_STAGE ? { $is_empty: true } : { $eq: stage } } };
}

/** What a column's end does: read the stage's next page, or a failed one again. */
interface PagingActions {
  readonly loadMore: (stage: string) => void;
  readonly retry: (stage: string) => void;
}

export const PipelinePaging = createContext<PagingActions>({
  loadMore: () => undefined,
  retry: () => undefined,
});

const STAGE_PAGES = ['crm', 'opportunities', 'stage'] as const;
const stageKey = (stage: string) => [...STAGE_PAGES, stage] as const;

/** After a move, every CRM view reads again. A stage page still on its first read is cancelled
 * first: query-core hands a refetch the read already in flight when the query has no data
 * (query-core 5.108.4, Query.fetch), and that read began before the move. */
export async function refreshAfterMove(client: QueryClient): Promise<void> {
  await client.cancelQueries({ queryKey: STAGE_PAGES });
  await client.invalidateQueries({ queryKey: ['crm'] });
}

interface PageRef {
  readonly stage: string;
  readonly page: number;
}

/** The pipeline reads each stage on its own, 25 deals a page, one query per page loaded, so a
 * move's refetch of ['crm'] reads every loaded page again and none drifts. A deal two pages
 * both hold (one read before a move, one after) is kept as its latest version. */
export function useStageDeals(stageIds: readonly string[]) {
  const queryClient = useQueryClient();
  const [loaded, setLoaded] = useState<Readonly<Record<string, number>>>({});
  const refs = useMemo<readonly PageRef[]>(
    () =>
      [...stageIds, NO_STAGE].flatMap((stage) =>
        Array.from({ length: loaded[stage] ?? 1 }, (_, index) => ({ stage, page: index + 1 })),
      ),
    [stageIds, loaded],
  );
  const combine = useCallback(
    (results: readonly UseQueryResult<CRMPage>[]) => combinePages(refs, results),
    [refs],
  );
  const deals = useQueries({
    queries: refs.map(({ stage, page }) => ({
      queryKey: [...stageKey(stage), page],
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        fetchCRMList('opportunities', { page, filter: stageFilter(stage) }, signal),
      retry: false,
    })),
    combine,
  });
  const loadMore = useCallback((stage: string) => {
    setLoaded((current) => ({ ...current, [stage]: (current[stage] ?? 1) + 1 }));
  }, []);
  const retry = useCallback(
    (stage: string) => {
      void queryClient.refetchQueries({
        queryKey: stageKey(stage),
        predicate: (query) => query.state.status === 'error',
      });
    },
    [queryClient],
  );
  return { ...deals, loadMore, retry };
}

export function combinePages(
  refs: readonly PageRef[],
  results: readonly UseQueryResult<CRMPage>[],
): StageDeals {
  const byId = new Map<string, CRMRecord>();
  const paging: Record<string, StagePaging> = {};
  const firsts: UseQueryResult<CRMPage>[] = [];
  refs.forEach((ref, index) => {
    const result = results[index];
    if (result === undefined) return;
    if (ref.page === 1) firsts.push(result);
    for (const record of result.data?.items ?? []) {
      const held = byId.get(record.id);
      if (held === undefined || held.attributes.updated_at < record.attributes.updated_at)
        byId.set(record.id, record);
    }
    // The stage's pages come in order: the last one says whether there is more.
    const before = paging[ref.stage];
    paging[ref.stage] = {
      hasMore: result.data?.has_more ?? result.isPending,
      loading: (before?.loading ?? false) || result.isFetching,
      failed: (before?.failed ?? false) || result.isError,
    };
  });
  const failed = firsts.length > 0 && firsts.every((result) => result.isError);
  return {
    records: [...byId.values()],
    paging,
    pending:
      !firsts.some((result) => result.data !== undefined) &&
      firsts.some((result) => result.isPending),
    error: failed ? firsts[0]?.error : null,
  };
}
