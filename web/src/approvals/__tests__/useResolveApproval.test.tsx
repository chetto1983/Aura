import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { act, renderHook } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ACTIVITY_KEY } from '../../activity/activityApi';
import { APPROVAL_GRANTS_KEY } from '../useApprovalGrants';
import { APPROVALS_KEY, useResolveApproval } from '../useApprovals';

afterEach(() => {
  vi.unstubAllGlobals();
});

function resolveAnswering(status: number) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ outcome: 'continue', remaining: 0 }), {
          status,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    ),
  );
}

function renderResolve() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidate = vi.spyOn(client, 'invalidateQueries');
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const { result } = renderHook(() => useResolveApproval(), { wrapper });
  const invalidated = () => invalidate.mock.calls.map(([filters]) => filters?.queryKey);
  return { result, invalidated };
}

// A decided card refreshes, on whichever surface it was decided, the pending queue, the Activity
// panel and the standing grants an "always" adds to (spec 2026-12-20, Approvazioni amendment).
describe('useResolveApproval', () => {
  it('refreshes the queue, the Activity panel and the grants after a decision', async () => {
    resolveAnswering(200);
    const { result, invalidated } = renderResolve();
    await act(() => result.current.mutateAsync({ token: 't1', action: 'accept', content: 'once' }));
    expect(invalidated()).toEqual([[APPROVALS_KEY], [ACTIVITY_KEY], [APPROVAL_GRANTS_KEY]]);
  });

  it('refreshes nothing when the decision failed', async () => {
    resolveAnswering(500);
    const { result, invalidated } = renderResolve();
    await act(async () => {
      await expect(result.current.mutateAsync({ token: 't1', action: 'decline' })).rejects.toThrow(
        'HTTP 500',
      );
    });
    expect(invalidated()).toEqual([]);
  });
});
