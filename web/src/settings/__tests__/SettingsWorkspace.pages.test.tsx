import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import '../../i18n/i18n';
import { servePhone, serveSettings } from '../../test/settingsServer';
import SettingsWorkspace from '../SettingsWorkspace';

// The four pages with their real panels: what only the whole page can show, one title and no
// heading twice, and a member's browser asking nothing of an admin's routes.

const PAGES = [
  ['mail', 'Mail and calendar', /Manage accounts/],
  ['permissions', "Aura's permissions", /Nothing approved for good/],
  ['sharing', 'Shared links', /no shared conversations/i],
  ['security', 'Security', /Turn on two-step sign-in/],
] as const;

const ADMIN_ROUTE = /\/api\/(admin\/|mail\/provider-apps|settings($|\/(?!chatgpt)))/;

function draw(settings: string) {
  const { asked } = serveSettings({
    '/api/auth/config': { provider: 'authula' },
    '/api/mail-alert': { enabled: true, sentence: '', memory: false, documents: false },
    '/api/approvals/grants': [],
    '/api/approvals/policies': [],
    '/api/approvals/policies/tools': [],
    '/api/shares': [],
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(['me'], {
    identity_id: 'member',
    capabilities: ['agent.run', 'governance.write'],
    totp_enabled: false,
  });
  const router = createMemoryRouter(
    [{ path: '*', element: <SettingsWorkspace onCreateIdentity={vi.fn()} /> }],
    { initialEntries: [{ pathname: '/', state: { surface: 'settings', page: settings } }] },
  );
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return asked;
}

describe.each(PAGES)('the settings page %s of a member', (id, name, settled) => {
  beforeEach(() => {
    servePhone(false);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('has one title, no heading twice, and asks nothing of an admin route', async () => {
    const asked = draw(id);
    await screen.findByText(settled);
    const title = screen.getByRole('heading', { level: 1 });
    expect(title).toHaveTextContent(name);
    expect(title).not.toHaveClass('sr-only');
    const page = screen.getByRole('region', { name, description: '' });
    const headings = [...page.querySelectorAll('h1, h2, h3, h4')].map((h) => h.textContent);
    expect(new Set(headings).size).toBe(headings.length);
    await waitFor(() => {
      expect(asked.length).toBeGreaterThan(0);
    });
    expect(asked.filter((request) => ADMIN_ROUTE.test(request))).toEqual([]);
  });
});
