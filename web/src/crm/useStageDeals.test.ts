import { QueryClient, QueryObserver, type UseQueryResult } from '@tanstack/react-query';
import { describe, expect, it, vi } from 'vitest';
import type { CRMPage, CRMRecord } from './crmApi';
import { dealCard, NO_STAGE } from './crmModel';
import { combinePages, keepsColumn, refreshAfterMove, stageFilter } from './useStageDeals';

function deal(id: string, stage: string, updatedAt: string): CRMRecord {
  return {
    id,
    attributes: {
      name: id,
      created_at: '2026-12-06T08:00:00.000000Z',
      updated_at: updatedAt,
      custom_fields: { stage: { id: stage, label: stage } },
    },
  };
}

function answered(items: readonly CRMRecord[], hasMore = false): UseQueryResult<CRMPage> {
  return {
    data: { items, page: 1, per_page: 25, total: items.length, has_more: hasMore },
    isFetching: false,
    isError: false,
    isPending: false,
    error: null,
  } as unknown as UseQueryResult<CRMPage>;
}

const pendingPage = {
  data: undefined,
  isFetching: true,
  isError: false,
  isPending: true,
  error: null,
} as unknown as UseQueryResult<CRMPage>;

const failedPage = {
  data: undefined,
  isFetching: false,
  isError: true,
  isPending: false,
  error: new Error('down'),
} as unknown as UseQueryResult<CRMPage>;

describe('useStageDeals', () => {
  it('filters a stage by its option id, and the deals without one as empty', () => {
    expect(stageFilter('pro')).toEqual({ custom_fields: { stage: { $eq: 'pro' } } });
    expect(stageFilter(NO_STAGE)).toEqual({ custom_fields: { stage: { $is_empty: true } } });
  });

  it('keeps a deal two pages hold once, as its latest version', () => {
    // Read in 'pro' before a move, in 'neg' after: the later one wins.
    const refs = [
      { stage: 'pro', page: 1 },
      { stage: 'neg', page: 1 },
    ];
    const moved = combinePages(refs, [
      answered([
        deal('d1', 'pro', '2026-12-06T08:00:00Z'),
        deal('d2', 'pro', '2026-12-06T08:00:00Z'),
      ]),
      answered([deal('d1', 'neg', '2026-12-06T09:00:00Z')]),
    ]);
    expect(moved.records.map((record) => `${record.id}:${dealCard(record).column}`)).toEqual([
      'd1:neg',
      'd2:pro',
    ]);
  });

  it("reads a stage's state off its pages: more after the last, failed if any failed", () => {
    const refs = [
      { stage: 'pro', page: 1 },
      { stage: 'pro', page: 2 },
      { stage: 'neg', page: 1 },
    ];
    const state = combinePages(refs, [answered([], true), failedPage, answered([], true)]);
    expect(state.paging).toEqual({
      pro: { hasMore: false, loading: false, failed: true },
      neg: { hasMore: true, loading: false, failed: false },
    });
    expect(state.error).toBeNull();
    const down = combinePages(refs.slice(0, 1), [failedPage]);
    expect(down.error).toBeInstanceOf(Error);
  });

  it('says a page on its first read is more to come, loading, and keeps its column', () => {
    const refs = [
      { stage: 'pro', page: 1 },
      { stage: 'pro', page: 2 },
    ];
    const state = combinePages(refs, [answered([], true), pendingPage]);
    expect(state.paging.pro).toEqual({ hasMore: true, loading: true, failed: false });
    expect(state.pending).toBe(false);
    expect(keepsColumn(state.paging.pro)).toBe(true);
    const refetching = { ...answered([]), isFetching: true } as UseQueryResult<CRMPage>;
    const quiet = combinePages(refs.slice(0, 1), [refetching]).paging.pro;
    expect(quiet).toEqual({ hasMore: false, loading: true, failed: false });
    expect(keepsColumn(quiet)).toBe(false);
  });

  it('reads a page again after a move instead of taking the read begun before it', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const answers: ((stage: string) => void)[] = [];
    const key = ['crm', 'opportunities', 'stage', 'pro', 2];
    const observer = new QueryObserver(client, {
      queryKey: key,
      queryFn: () =>
        new Promise<string>((resolve) => {
          answers.push(resolve);
        }),
    });
    const unsubscribe = observer.subscribe(() => undefined);
    expect(answers).toHaveLength(1);
    const refreshed = refreshAfterMove(client);
    // The read begun before the move answers with what it saw then; it is not the one kept.
    answers[0]?.('before the move');
    await vi.waitFor(() => {
      expect(answers).toHaveLength(2);
    });
    answers[1]?.('after the move');
    await refreshed;
    expect(client.getQueryData(key)).toBe('after the move');
    unsubscribe();
  });
});
