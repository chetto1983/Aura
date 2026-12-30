import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider, onlineManager } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { usePauseTask } from './useSchedulerMutations';

afterEach(() => {
  onlineManager.setOnline(true);
  vi.unstubAllGlobals();
});

function hook(networkMode?: 'always') {
  const client = new QueryClient();
  const wrapper = ({ children }: { readonly children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.reject(new TypeError('Failed to fetch'))),
  );
  onlineManager.setOnline(false);
  const view = renderHook(() => usePauseTask(networkMode), { wrapper });
  act(() => {
    view.result.current.mutate('t1');
  });
  return view.result;
}

describe('a scheduler verb with no network', () => {
  it('waits for it, as the board always did', async () => {
    const result = hook();
    await waitFor(() => {
      expect(result.current.isPaused).toBe(true);
    });
    expect(fetch).not.toHaveBeenCalled();
  });

  it('fails at once for who asks so', async () => {
    const result = hook('always');
    await waitFor(() => {
      expect(result.current.isError).toBe(true);
    });
  });
});
