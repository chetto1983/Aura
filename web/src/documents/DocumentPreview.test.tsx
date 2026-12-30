import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { DETAILS, renderDetail, stubServer, urlOf } from './documentsTestServer';
import i18n from '@/i18n/i18n';
import { mediaQueryList } from '@/test/mediaQuery';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});
afterEach(() => {
  vi.unstubAllGlobals();
});

/** openFile opens the invoice as if its file were the given one. */
async function openFile(fileName: string, fileType: string, phone = false) {
  if (phone) vi.stubGlobal('matchMedia', (query: string) => mediaQueryList(query, true));
  stubServer();
  const original = fetch;
  const file = {
    ...DETAILS.d2,
    file_name: fileName,
    source_key: `chat/${fileName}`,
    file_type: fileType,
    raw_sha256: 'abc',
  };
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const { pathname } = new URL(urlOf(input), location.origin);
      if (pathname === '/api/documents/d2') return Promise.resolve(Response.json(file));
      if (pathname === '/api/filemanager/direct') return Promise.resolve(new Response('bytes'));
      return original(input, init);
    }),
  );
  renderDetail('d2');
  await screen.findByRole('heading', { name: /^offerta/ });
}
const openMore = () => {
  fireEvent.keyDown(screen.getByRole('button', { name: 'Altro' }), { key: 'Enter' });
  return screen.findByRole('menu');
};
const app = () => document.querySelector('iframe')?.getAttribute('src');

it('shows a PDF as paper, with the editor one step behind it', async () => {
  await openFile('offerta.pdf', 'pdf');
  await screen.findByRole('region', { name: 'Foglio' });
  expect(app()).toBeUndefined();
  fireEvent.click(within(await openMore()).getByRole('menuitem', { name: 'Modifica' }));
  await waitFor(() => {
    expect(app()).toBe('/apps/pdfcraft/?host=parent');
  });
  expect(screen.queryByRole('region', { name: 'Foglio' })).toBeNull();
});

it('shows a PDF as paper on the phone too, and offers no editor there', async () => {
  await openFile('offerta.pdf', 'pdf', true);
  await screen.findByRole('region', { name: 'Foglio' });
  expect(within(await openMore()).queryByRole('menuitem', { name: 'Modifica' })).toBeNull();
  expect(app()).toBeUndefined();
});

it.each([
  ['offerta.docx', 'word', 'wordcraft'],
  ['offerta.xlsx', 'spreadsheet', 'gridcraft'],
  ['offerta.pptx', 'presentation', 'deckcraft'],
])('opens %s in its own app on a computer', async (name, type, craft) => {
  await openFile(name, type);
  await waitFor(() => {
    expect(app()).toBe(`/apps/${craft}/?host=parent`);
  });
});

it('shows the first page of a Word file on the phone, and says so when there is none', async () => {
  await openFile('offerta.docx', 'word', true);
  const picture = await screen.findByRole('img', { name: 'offerta.docx' });
  expect(picture.getAttribute('src')).toBe('/api/documents/d2/thumbnail?v=abc');
  expect(app()).toBeUndefined();
  fireEvent.error(picture);
  expect(screen.getByText('Qui questo file non si può mostrare.')).toBeTruthy();
});

it.each([
  ['a computer', false],
  ['a phone', true],
])(
  'shows the picture kept of a file with no viewer, on %s, before saying it cannot',
  async (_, phone) => {
    await openFile('offerta.ppsx', 'presentation', phone);
    const picture = await screen.findByRole('img', { name: 'offerta.ppsx' });
    expect(picture.getAttribute('src')).toBe('/api/documents/d2/thumbnail?v=abc');
    expect(screen.queryByText('Qui questo file non si può mostrare.')).toBeNull();
    fireEvent.error(picture);
    expect(screen.getByText('Qui questo file non si può mostrare.')).toBeTruthy();
  },
);

it('shows a text by its picture on the phone, and to read on the whole screen', async () => {
  await openFile('offerta.txt', 'text', true);
  expect(await screen.findByRole('img', { name: 'offerta.txt' })).toBeTruthy();
  fireEvent.click(screen.getByRole('button', { name: 'Apri il foglio a tutto schermo' }));
  expect(await screen.findByText('bytes')).toBeTruthy();
  expect(screen.queryByRole('img', { name: 'offerta.txt' })).toBeNull();
});

it('shows a text itself on the phone when no picture is kept', async () => {
  await openFile('offerta.txt', 'text', true);
  fireEvent.error(await screen.findByRole('img', { name: 'offerta.txt' }));
  expect(await screen.findByText('bytes')).toBeTruthy();
  expect(screen.queryByText('Qui questo file non si può mostrare.')).toBeNull();
});
