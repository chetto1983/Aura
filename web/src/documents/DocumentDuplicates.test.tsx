import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { UploadQueue } from './DocumentUpload';
import { renderDetail, renderDocuments, stubServer, urlOf } from './documentsTestServer';
import type { useDocumentUploads } from './useDocumentUploads';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

const COPY = 'fattura_2026_044 copia.pdf';

it('the detail links the documents that hold the same bytes, and says nothing when none does', async () => {
  stubServer();
  const first = renderDetail('d2');
  const section = await screen.findByRole('region', { name: 'Duplicati' });
  expect(within(section).getByRole('link', { name: COPY }).getAttribute('href')).toContain('d9');
  first.unmount();
  renderDetail('d3');
  await screen.findByRole('heading', { name: 'ddt_2026_118.pdf' });
  expect(screen.queryByRole('region', { name: 'Duplicati' })).toBeNull();
});

function queueOf(documentId: string): ReturnType<typeof useDocumentUploads> {
  return {
    items: [
      { key: 'k', name: 'copia.pdf', status: 'ready', sourceKey: 'uploads/copia.pdf', documentId },
    ],
    lookupFailed: false,
    add: vi.fn(),
    retry: vi.fn(),
    dismiss: vi.fn(),
  } as unknown as ReturnType<typeof useDocumentUploads>;
}

function renderQueue(documentId: string) {
  const router = createMemoryRouter(
    [{ path: '/documents/*', element: <UploadQueue queue={queueOf(documentId)} /> }],
    { initialEntries: ['/documents/processing'] },
  );
  return render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

it('the most recent copy warns, naming the older file; the first copy and a unique file do not', async () => {
  stubServer();
  const view = renderQueue('d2');
  const alert = await screen.findByRole('alert');
  expect(alert.textContent).toContain('Gli stessi byte sono già');
  expect(within(alert).getByRole('link', { name: COPY })).toBeTruthy();
  view.unmount();
  for (const id of ['d9', 'd3']) {
    const quiet = renderQueue(id);
    await screen.findByRole('link', { name: 'Apri documento' });
    // The detail must have been answered, or "no alert" would only mean "not loaded yet".
    await waitFor(() => {
      expect(
        vi.mocked(fetch).mock.calls.some(([url]) => urlOf(url).endsWith(`/api/documents/${id}`)),
      ).toBe(true);
    });
    await act(() => new Promise((resolve) => setTimeout(resolve, 50)));
    expect(screen.queryByRole('alert'), id).toBeNull();
    quiet.unmount();
  }
});

it('the Duplicati toggle asks the list for duplicates only, and the address keeps it', async () => {
  const server = stubServer();
  const { router } = renderDocuments();
  const toggle = await screen.findByRole('button', { name: 'Duplicati' }, { timeout: 10_000 });
  expect(toggle.getAttribute('aria-pressed')).toBe('false');
  fireEvent.click(toggle);
  await waitFor(() => {
    expect(server.lists.at(-1)?.get('duplicates')).toBe('true');
  });
  expect(router.state.location.search).toContain('duplicates=true');
  expect(screen.getByRole('button', { name: 'Duplicati' }).getAttribute('aria-pressed')).toBe(
    'true',
  );
});
