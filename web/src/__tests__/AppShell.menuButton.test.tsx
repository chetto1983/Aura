import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { use, type ReactNode } from 'react';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import '../i18n/i18n';
import { AppShell } from '../AppShell';

// Which pages carry a button to the navigation drawer besides the header's.

// Set, the Documents page never arrives: it suspends as a lazy chunk on a slow line does.
const documentsChunk = vi.hoisted((): { pending?: Promise<never> } => ({}));
vi.mock('../documents/DocumentsSurface', () => ({
  default: function DocumentsStub({ mobileMenu }: { readonly mobileMenu?: ReactNode }) {
    if (documentsChunk.pending !== undefined) use(documentsChunk.pending);
    return <section aria-label="Documents workspace">{mobileMenu}</section>;
  },
}));
// A page handed a menu button would show it, so these two show that they are handed none.
vi.mock('../crm/CRMWorkspace', () => ({
  default: ({ mobileMenu }: { readonly mobileMenu?: ReactNode }) => (
    <section aria-label="CRM workspace">{mobileMenu}</section>
  ),
}));
vi.mock('../board/BoardWorkspace', () => ({
  default: ({ mobileMenu }: { readonly mobileMenu?: ReactNode }) => (
    <section aria-label="Board workspace">{mobileMenu}</section>
  ),
}));
vi.mock('../chat/ExternalStoreChat', () => ({ ExternalStoreChat: () => null }));
vi.mock('../activity/ActivityPanel', () => import('@/test/activityPanelStub'));

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      const body = url.includes('/api/conversations') ? '[]' : '{"ok":true,"ready":true,"deps":{}}';
      return Promise.resolve(new Response(body, { status: 200 }));
    }),
  );
});

afterEach(() => {
  delete documentsChunk.pending;
  vi.unstubAllGlobals();
});

function open(page: string) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <AppShell />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  const header = screen.getByRole('navigation', { name: 'Primary' });
  fireEvent.click(within(header).getByRole('button', { name: page }));
}

describe('AppShell — a page’s own menu button', () => {
  // The Drawer is lg:hidden; a button shown above it opened nothing (the CRM, 2026-12-07).
  it('shows the Documents navigation button only where its drawer shows', async () => {
    open('Documents');

    const documents = await screen.findByRole('region', { name: 'Documents workspace' });
    const button = within(documents).getByRole('button', { name: 'Open navigation' });
    expect(button.className.split(' ')).toContain('lg:hidden');
    fireEvent.click(button);
    const overlay = screen.getByRole('dialog', { name: 'Aura' }).parentElement;
    expect(overlay?.className.split(' ')).toContain('lg:hidden');
  });

  it('keeps the Documents menu button while the page’s code loads', async () => {
    documentsChunk.pending = new Promise<never>(() => undefined);
    open('Documents');

    // The page's own row, not the header's: CSS hides that one on a phone here.
    await screen.findByText('Loading files...');
    const workspace = screen.getByRole('region', { name: 'Documents' });
    fireEvent.click(within(workspace).getByRole('button', { name: 'Open navigation' }));
    expect(screen.getByRole('dialog', { name: 'Aura' })).toBeTruthy();
  });

  it.each(['Board', 'CRM'])('gives %s no menu button of its own', async (name) => {
    open(name);

    const page = await screen.findByRole('region', { name: `${name} workspace` });
    expect(within(page).queryByRole('button')).toBeNull();
  });
});
