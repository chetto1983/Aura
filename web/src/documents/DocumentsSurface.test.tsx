import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { documentsClient, stubServer } from './documentsTestServer';
import DocumentsSurface from './DocumentsSurface';
import i18n from '@/i18n/i18n';
import { PHONE_QUERY } from '@/shell/breakpoints';

vi.mock('@/files/FilesWorkspace', () => ({ default: () => <p>file manager</p> }));

afterEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  vi.unstubAllGlobals();
});

it('accepts a file drop and keeps successful uploads waiting across document destinations', async () => {
  await act(() => i18n.changeLanguage('en'));
  stubServer();
  const original = fetch;
  const folders: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const raw = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      const url = new URL(raw, 'http://test');
      if (url.pathname === '/api/filemanager/upload') {
        const folder = url.searchParams.get('id') ?? '';
        folders.push(folder);
        return Promise.resolve(new Response(JSON.stringify({ id: `${folder}new.pdf` })));
      }
      return original(input, init);
    }),
  );
  mount('/documents');
  const heading = await screen.findByRole('heading', { name: 'All' });
  expect(screen.getAllByRole('button', { name: 'Upload' })).toHaveLength(1);
  fireEvent.drop(heading, {
    dataTransfer: {
      files: [new File(['one'], 'new.pdf'), new File(['two'], 'new.pdf')],
      types: ['Files'],
    },
  });
  await waitFor(() => {
    expect(folders).toHaveLength(2);
  });
  expect(await screen.findAllByText('Reading it')).toHaveLength(2);
  const nav = () => within(screen.getByRole('navigation', { name: 'Document navigation' }));
  fireEvent.click(nav().getByRole('link', { name: 'Trash' }));
  expect(await screen.findByText('preventivo.pdf')).toBeTruthy();
  fireEvent.click(nav().getByRole('link', { name: /^All/ }));
  expect(await screen.findAllByText('Reading it')).toHaveLength(2);
  expect(folders).toHaveLength(2);
  fireEvent.click(nav().getByRole('link', { name: 'Files' }));
  const files = await screen.findByText('file manager');
  fireEvent.drop(files, {
    dataTransfer: { files: [new File(['owned by file manager'], 'other.pdf')], types: ['Files'] },
  });
  expect(folders).toHaveLength(2);
});

function mount(path = '/documents') {
  const router = createMemoryRouter(
    [{ path: '/documents/*', element: <DocumentsSurface onAskAura={vi.fn()} /> }],
    {
      initialEntries: [path],
    },
  );
  const result = render(
    <QueryClientProvider client={documentsClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { ...result, router };
}
it('opens the list and the papers to check, through back and reload', async () => {
  await act(() => i18n.changeLanguage('en'));
  const server = stubServer();
  const { router, unmount } = mount();
  expect(await screen.findByRole('heading', { name: 'All' })).toBeTruthy();
  expect(screen.queryByText('file manager')).toBeNull();
  const nav = screen.getByRole('navigation', { name: 'Document navigation' });
  fireEvent.click(within(nav).getByRole('link', { name: /^To check/ }));
  await waitFor(() => {
    expect(server.lists.at(-1)?.get('inbox')).toBe('true');
  });
  const path = router.state.location.pathname + router.state.location.search;
  await act(() => router.navigate(-1));
  expect(await screen.findByRole('heading', { name: 'All' })).toBeTruthy();
  unmount();
  mount(path);
  expect(await screen.findByRole('heading', { name: 'To check' })).toBeTruthy();
});

it('keeps the search, the filters and the more button in sight on a phone', async () => {
  await act(() => i18n.changeLanguage('en'));
  stubServer();
  vi.stubGlobal(
    'matchMedia',
    vi.fn((query: string) => ({
      matches: query === PHONE_QUERY,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  );
  mount('/documents/library?type=t-fattura');
  expect(await screen.findByRole('searchbox', { name: 'Search titles and text' })).toBeTruthy();
  expect(await screen.findByRole('button', { name: /Type: Fattura/ })).toBeTruthy();
  for (const name of ['Correspondent', 'Type', 'Tags', 'Date', 'More options'])
    expect(screen.getByRole('button', { name })).toBeTruthy();
  expect(screen.queryByRole('group', { name: 'Display' })).toBeNull();
});
