import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { renderDocuments, stubServer } from './documentsTestServer';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});
afterEach(() => {
  vi.unstubAllGlobals();
});

const COMPANY = 'Scrivi la tua azienda nel profilo: così non la scambio per chi ti scrive.';
const MANY = '120 documenti di prima sono ancora vuoti';

function withLines(before: number, needs_company: boolean) {
  const server = stubServer();
  server.fill.before = before;
  server.fill.needs_company = needs_company;
  return server;
}

const posted = (server: ReturnType<typeof stubServer>) =>
  server.writes.map((write) => `${write.method} ${write.path}`);

describe('the lines over the documents', () => {
  it.each(['/documents/library', '/documents/inbox', '/documents'])(
    'says both, each with its button, on %s',
    async (path) => {
      withLines(120, true);
      renderDocuments(path);
      expect(await screen.findByText(MANY)).toBeTruthy();
      expect(screen.getByRole('button', { name: 'Compilali' })).toBeTruthy();
      expect(screen.getByText(COMPANY)).toBeTruthy();
      expect(screen.getByRole('link', { name: 'Apri il profilo' }).getAttribute('href')).toBe(
        '/?settings=profile',
      );
    },
  );

  it('says one paper in words', async () => {
    withLines(1, false);
    renderDocuments();
    expect(await screen.findByText('Un documento di prima è ancora vuoto')).toBeTruthy();
    expect(screen.queryByText(COMPANY)).toBeNull();
  });

  it('says nothing when there is nothing to say', async () => {
    withLines(0, false);
    const { client } = renderDocuments();
    await waitFor(() => {
      expect(client.getQueryData(['documents', 'documents-test', 'fill'])).toBeDefined();
    });
    expect(screen.queryByRole('button', { name: 'Compilali' })).toBeNull();
    expect(screen.queryByRole('link', { name: 'Apri il profilo' })).toBeNull();
  });

  it('is not on a page that is not Documenti', async () => {
    withLines(120, true);
    renderDocuments('/documents/trash');
    await screen.findByText('preventivo.pdf');
    expect(screen.queryByText(MANY)).toBeNull();
    expect(screen.queryByText(COMPANY)).toBeNull();
  });

  it('takes the line of the papers from before away as soon as it is pressed', async () => {
    const server = withLines(120, false);
    renderDocuments();
    fireEvent.click(await screen.findByRole('button', { name: 'Compilali' }));
    await waitFor(() => {
      expect(screen.queryByText(MANY)).toBeNull();
    });
    expect(posted(server)).toEqual(['POST /api/documents/fill/before']);
  });

  it('dismisses the company line', async () => {
    const server = withLines(0, true);
    renderDocuments();
    fireEvent.click(await screen.findByRole('button', { name: 'Chiudi' }));
    await waitFor(() => {
      expect(screen.queryByText(COMPANY)).toBeNull();
    });
    expect(posted(server)).toEqual(['POST /api/documents/fill/company-line']);
  });

  it('takes the company line away when the profile is filled while the page is open', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const server = withLines(0, true);
    renderDocuments();
    expect(await screen.findByText(COMPANY)).toBeTruthy();
    server.fill.needs_company = false;
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    await waitFor(() => {
      expect(screen.queryByText(COMPANY)).toBeNull();
    });
    vi.useRealTimers();
  });

  it('keeps the line and says so when the press does not go through', async () => {
    const server = stubServer(7, [], { status: 503, body: { error: 'unavailable' } });
    server.fill.before = 120;
    renderDocuments();
    fireEvent.click(await screen.findByRole('button', { name: 'Compilali' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.getByText(MANY)).toBeTruthy();
  });
});
