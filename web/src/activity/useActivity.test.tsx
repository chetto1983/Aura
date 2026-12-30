import { act, renderHook } from '@testing-library/react';
import { focusManager, QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createElement, type ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useActivity } from './useActivity';

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response('{}'))),
  );
});

afterEach(() => {
  focusManager.setFocused(undefined);
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const tick = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

describe('useActivity', () => {
  it('asks every 10 seconds while the page is visible, and not while it is hidden', async () => {
    const client = new QueryClient();
    renderHook(useActivity, {
      wrapper: ({ children }: { readonly children: ReactNode }) =>
        createElement(QueryClientProvider, { client }, children),
    });
    await tick(0);
    expect(fetch).toHaveBeenCalledTimes(1);
    await tick(10_000);
    expect(fetch).toHaveBeenCalledTimes(2);
    focusManager.setFocused(false);
    await tick(60_000);
    expect(fetch).toHaveBeenCalledTimes(2);
  });

  it('asks once every 10 seconds, however many read it and whenever they arrive', async () => {
    const client = new QueryClient();
    const mount = () =>
      renderHook(useActivity, {
        wrapper: ({ children }: { readonly children: ReactNode }) =>
          createElement(QueryClientProvider, { client }, children),
      });
    const first = mount();
    await tick(3_000);
    mount();
    await tick(3_000);
    mount();
    expect(fetch).toHaveBeenCalledTimes(1);
    await tick(24_000);
    expect(fetch).toHaveBeenCalledTimes(4);
    first.unmount();
    await tick(10_000);
    expect(fetch).toHaveBeenCalledTimes(5);
  });
});
