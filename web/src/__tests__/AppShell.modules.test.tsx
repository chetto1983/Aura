import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { AppShell } from '../AppShell';
import '../i18n/i18n';
import { fetchOnboardingStatus } from '../onboarding/onboardingApi';

// An administrator turns the CRM off while someone is reading it: that person is left on the chat
// with the CRM gone from the list, not on a page whose every read answers an error.

vi.mock('../activity/ActivityPanel', () => import('@/test/activityPanelStub'));
vi.mock('../chat/ExternalStoreChat', () => ({
  ExternalStoreChat: () => <p>the chat</p>,
}));
vi.mock('../crm/CRMWorkspace', () => ({ default: () => <p>the CRM</p> }));
vi.mock('../onboarding/onboardingApi', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../onboarding/onboardingApi')>();
  return { ...actual, fetchOnboardingStatus: vi.fn() };
});

let modules: readonly string[];

beforeEach(() => {
  modules = ['crm'];
  vi.mocked(fetchOnboardingStatus).mockResolvedValue({
    required: false,
    completed: true,
    skipped: false,
    routeRequired: false,
  });
  localStorage.setItem('aura.shell.surface', 'crm');
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const { pathname } = new URL(
        input instanceof Request ? input.url : String(input),
        'http://cockpit',
      );
      const body =
        pathname === '/api/me'
          ? { identity_id: 'member', capabilities: ['agent.run'], modules }
          : pathname === '/api/conversations'
            ? []
            : { ok: true, ready: true, deps: {} };
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
    }),
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

it('leaves the CRM for the chat when its module is turned off', async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const router = createMemoryRouter([{ path: '/*', element: <AppShell /> }], {
    initialEntries: ['/'],
  });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  expect(await screen.findByText('the CRM')).toBeTruthy();
  expect(screen.queryAllByText('CRM').length).toBeGreaterThan(0);

  modules = [];
  await act(() => client.invalidateQueries({ queryKey: ['me'] }));

  expect(await screen.findByText('the chat')).toBeTruthy();
  await waitFor(() => {
    expect(screen.queryByText('the CRM')).toBeNull();
  });
  expect(screen.queryAllByText('CRM')).toHaveLength(0);
});
