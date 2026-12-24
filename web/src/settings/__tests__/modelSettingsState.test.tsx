import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createElement, type ReactNode } from 'react';
import { ALL_SETTINGS } from '../modelSettingsDefs';
import { useModelSettings } from '../modelSettingsState';

// No page shows "Reset" beside the embedding route, so what a reset does to an unapplied route is
// proven here, on the state the pages share.

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('useModelSettings', () => {
  it('keeps an unapplied route while another row is restored', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{"settings":[],"routes":[]}', { status: 200 }))),
    );
    const client = new QueryClient();
    const { result } = renderHook(() => useModelSettings(ALL_SETTINGS), {
      wrapper: ({ children }: { readonly children: ReactNode }) =>
        createElement(QueryClientProvider, { client }, children),
    });
    await waitFor(() => {
      expect(result.current.loaded).toBeDefined();
    });
    act(() => {
      result.current.setValue('AURA_EMBED_MODEL', 'emb/one');
    });
    await act(() => result.current.resetSetting('AURA_LOOP_MAX_STEPS'));
    expect(result.current.loaded?.values.AURA_EMBED_MODEL).toBe('emb/one');
    expect(result.current.loaded?.initial.AURA_EMBED_MODEL).toBe('');
  });
});
