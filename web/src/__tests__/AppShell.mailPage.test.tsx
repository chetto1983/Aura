import { StrictMode } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../i18n/i18n';
import { AppShell } from '../AppShell';

// Operator, 2026-12-24: a tapped mail notification opened the mail client as a whole page, with no
// way back to Aura. A mail page has an address in the cockpit, which shows it inside Posta.

vi.mock('../admin/useAdmin', () => ({ useCapabilities: () => ({ isAdmin: false }) }));
vi.mock('../onboarding/onboardingApi', () => ({
  fetchOnboardingStatus: () => Promise.resolve({ required: false }),
}));

const worker = new EventTarget();

function cockpit(...entries: string[]) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const router = createMemoryRouter(
    [
      { path: '/c/:id', element: <AppShell /> },
      { path: '/*', element: <AppShell /> },
    ],
    { initialEntries: entries },
  );
  render(
    <StrictMode>
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </StrictMode>,
  );
  return router;
}

const surface = () => document.querySelector<HTMLElement>('.aura-shell')?.dataset.surface;
const mail = () => screen.queryByTitle<HTMLIFrameElement>('Mail');

describe('AppShell — a page of the mail client', () => {
  beforeEach(() => {
    localStorage.clear();
    Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: worker });
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : String(input);
        const body = url.includes('/api/conversations') ? '[]' : '{}';
        return Promise.resolve(new Response(body, { status: 200 }));
      }),
    );
  });

  afterEach(() => {
    Reflect.deleteProperty(navigator, 'serviceWorker');
    vi.unstubAllGlobals();
  });

  it.each([
    ['/mail/folder/f1', '/MailClient/folder/f1'],
    ['/mail/calendar?view=week&date=2026-12-24', '/MailClient/calendar?view=week&date=2026-12-24'],
    ['/mail/', '/MailClient/'],
    ['/mail', '/MailClient'],
  ])('opens %s in Posta, inside the cockpit', async (address, page) => {
    const router = cockpit(address);
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/');
    });
    expect(router.state.location.search).toBe('');
    expect(surface()).toBe('posta');
    expect(mail()?.getAttribute('src')).toBe(page);
    expect(document.querySelectorAll('iframe[title="Mail"]')).toHaveLength(1);
  });

  it('takes no other address for a mail page', () => {
    const router = cockpit('/mailbox');
    expect(router.state.location.pathname).toBe('/mailbox');
    expect(mail()).toBeNull();
  });

  it('opens the same page again, and Back returns to where the link was, chat and all', async () => {
    const router = cockpit('/c/one');
    for (const frames of [1, 2]) {
      const before = mail();
      await act(() => router.navigate('/mail/settings/accounts'));
      await waitFor(() => {
        expect(router.state.location.pathname).toBe('/c/one');
      });
      expect(surface()).toBe('posta');
      expect(mail()?.getAttribute('src')).toBe('/MailClient/settings/accounts');
      expect(mail(), `frame ${String(frames)}`).not.toBe(before);
      await act(() => router.navigate(-1));
      expect(surface()).toBe('chat');
      expect(router.state.location.pathname).toBe('/c/one');
    }
  });

  it('brings Posta forward when the mail client has opened a notification in its frame', async () => {
    cockpit('/mail/folder/f1');
    await waitFor(() => {
      expect(surface()).toBe('posta');
    });
    const frame = mail();
    fireEvent.click(await screen.findByRole('button', { name: 'Chat' }));
    expect(surface()).toBe('chat');
    act(() => {
      worker.dispatchEvent(
        new MessageEvent('message', { data: { type: 'gofer:notification', url: 'https://x/' } }),
      );
    });
    expect(surface()).toBe('posta');
    expect(mail()).toBe(frame);
  });
});
