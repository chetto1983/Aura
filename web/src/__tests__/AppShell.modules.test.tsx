import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClientProvider, useQuery } from '@tanstack/react-query';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { AppShell } from '../AppShell';
import { getJSON } from '../api/json';
import '../i18n/i18n';
import { fetchOnboardingStatus } from '../onboarding/onboardingApi';
import { createQueryClient } from '../queryClient';
import { MAIN_CHAT } from '../test/mainChat';

// An administrator turns the CRM off while someone else is reading it: at their next read of it
// that person is left on the chat with the CRM gone from the list, not on a page of errors.

vi.mock('../activity/ActivityPanel', () => import('@/test/activityPanelStub'));
vi.mock('../chat/ExternalStoreChat', () => ({
  ExternalStoreChat: () => <p>the chat</p>,
}));
vi.mock('../crm/CRMWorkspace', () => ({
  default: function Page() {
    const { refetch } = useQuery({
      queryKey: ['crm', 'summary'],
      queryFn: () => getJSON('/api/crm/summary'),
      retry: false,
    });
    return <button onClick={() => void refetch()}>the CRM</button>;
  },
}));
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
  sessionStorage.setItem('aura.shell.surface', 'crm');
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const { pathname } = new URL(
        input instanceof Request ? input.url : String(input),
        'http://cockpit',
      );
      if (pathname.startsWith('/api/crm') && modules.length === 0) {
        return Promise.resolve(new Response('{"error":"module_off"}', { status: 404 }));
      }
      const body =
        pathname === '/api/me'
          ? { identity_id: 'member', capabilities: ['agent.run'], modules }
          : pathname === '/api/conversations'
            ? [MAIN_CHAT]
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
  const router = createMemoryRouter([{ path: '/*', element: <AppShell /> }], {
    initialEntries: ['/'],
  });
  render(
    <QueryClientProvider client={createQueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  expect(await screen.findByText('the CRM')).toBeTruthy();
  expect(screen.queryAllByText('CRM').length).toBeGreaterThan(0);

  modules = [];
  fireEvent.click(screen.getByText('the CRM'));

  expect(await screen.findByText('the chat')).toBeTruthy();
  await waitFor(() => {
    expect(screen.queryByText('the CRM')).toBeNull();
  });
  expect(screen.queryAllByText('CRM')).toHaveLength(0);
});
