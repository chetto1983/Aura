import { act, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { labelNames } from './documentsModel';
import { IncomingRows } from './IncomingRows';
import { documentsClient, renderDetail, stubServer, urlOf } from './documentsTestServer';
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
  const row = {
    id: documentId,
    file_name: 'copia.pdf',
    indexed_at: '2026-12-30 10:00:00.000',
    values: [],
    fill: 'filled',
  };
  return {
    items: [{ key: 'k', name: 'copia.pdf', status: 'waiting', row }],
    lookupFailed: false,
    markSeen: vi.fn(),
  } as unknown as ReturnType<typeof useDocumentUploads>;
}

function renderQueue(documentId: string) {
  const router = createMemoryRouter(
    [
      {
        path: '/documents',
        element: (
          <IncomingRows
            uploads={queueOf(documentId)}
            ingestion={null}
            names={labelNames({ type: [], counterparty: [], tags: [] })}
            onOpen={vi.fn()}
          />
        ),
      },
    ],
    { initialEntries: ['/documents'] },
  );
  return render(
    <QueryClientProvider client={documentsClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

it('the most recent copy warns, naming the older file; the first copy and a unique file do not', async () => {
  stubServer();
  const view = renderQueue('d2');
  const alert = await screen.findByRole('alert');
  expect(alert.textContent).toContain('È già nell’archivio');
  expect(within(alert).getByRole('link', { name: COPY })).toBeTruthy();
  view.unmount();
  for (const id of ['d9', 'd3']) {
    const quiet = renderQueue(id);
    await screen.findByRole('button', { name: /^copia/ });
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
