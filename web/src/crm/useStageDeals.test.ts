import type { UseQueryResult } from '@tanstack/react-query';
import { describe, expect, it } from 'vitest';
import type { CRMPage, CRMRecord } from './crmApi';
import { dealCard, NO_STAGE } from './crmModel';
import { combinePages, stageFilter } from './useStageDeals';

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
});
