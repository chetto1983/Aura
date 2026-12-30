import { act, fireEvent, screen, waitFor } from '@testing-library/react';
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
/** onPhone goes to the paper, which the phone keeps behind a tab. */
const showPreview = () => {
  fireEvent.mouseDown(screen.getByRole('tab', { name: 'Anteprima' }), {
    button: 0,
    ctrlKey: false,
  });
};
const app = () => document.querySelector('iframe')?.getAttribute('src');

it('shows a PDF as paper, with the editor one step behind it', async () => {
  await openFile('offerta.pdf', 'pdf');
  await screen.findByRole('region', { name: 'Foglio' });
  expect(app()).toBeUndefined();
  fireEvent.click(screen.getByRole('button', { name: 'Modifica' }));
  await waitFor(() => {
    expect(app()).toBe('/apps/pdfcraft/?host=parent');
  });
  expect(screen.queryByRole('region', { name: 'Foglio' })).toBeNull();
});

it('shows a PDF as paper on the phone too, and offers no editor there', async () => {
  await openFile('offerta.pdf', 'pdf', true);
  showPreview();
  await screen.findByRole('region', { name: 'Foglio' });
  expect(screen.queryByRole('button', { name: 'Modifica' })).toBeNull();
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
  showPreview();
  const picture = await screen.findByRole('img', { name: 'offerta.docx' });
  expect(picture.getAttribute('src')).toBe('/api/documents/d2/thumbnail?v=abc');
  expect(app()).toBeUndefined();
  fireEvent.error(picture);
  expect(screen.getByText('Qui questo file non si può mostrare.')).toBeTruthy();
});
