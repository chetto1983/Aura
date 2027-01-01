import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, screen, within } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import type { CardFile } from '../approvalFiles';
import type { Approval } from '../useApprovals';
import { mail, renderCard } from './approvalCardHarness';

// A call that sends files shows them (spec 2027-01-01): the picture, the name and the size, never the
// path; what a file is comes from the server, which read its content.
const PHOTO: CardFile = {
  arg: 'attachments',
  name: 'prova.png',
  mime: 'image/png',
  size: 3_250_000,
};
const PDF: CardFile = { arg: 'attachments', name: 'nota.pdf', mime: 'application/pdf', size: 2048 };

function withFiles(files: unknown, over: Partial<Approval> = {}): Approval {
  const base = mail('t 1');
  const params = {
    ...base.presentation?.params,
    files: typeof files === 'string' ? files : JSON.stringify(files),
  };
  return { ...base, presentation: { key: 'approval.gateway.mutation', params }, ...over };
}

function items() {
  return within(screen.getByTestId('approval-files')).getAllByRole('listitem');
}

describe('the files of an approval', () => {
  beforeEach(async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ fields: [{ name: 'subject', value: 'Offerta' }] })),
        ),
      ),
    );
    await i18n.changeLanguage('it');
  });
  afterEach(async () => {
    vi.unstubAllGlobals();
    cleanup();
    await i18n.changeLanguage('en');
  });

  it('draws the picture with its name and size, after the values and before the answers', () => {
    renderCard({ approval: withFiles([PHOTO]) });
    const picture = screen.getByRole('img', { name: 'Anteprima di prova.png' });
    expect(picture.getAttribute('src')).toBe('/api/approvals/t%201/files/0');
    expect(items().map((item) => item.textContent)).toEqual(['prova.png 3,1 MB']);
    const terms = Array.from(screen.getByTestId('approval-args').querySelectorAll('dt'));
    expect(terms.map((term) => term.textContent)).toEqual(['A', 'Oggetto', 'Testo', 'Allegati']);
    const send = screen.getByRole('button', { name: 'Invia' });
    expect(picture.compareDocumentPosition(send) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('gives a tall picture a height of its own, which neither its load nor its failure changes', () => {
    renderCard({ approval: withFiles([PHOTO]) });
    const box = screen.getByRole('img', { name: 'Anteprima di prova.png' }).parentElement;
    expect(box?.className).toMatch(/\bh-40\b/);
    expect(screen.getByRole('img', { name: /Anteprima/ }).className).toMatch(
      /max-h-full.*max-w-full/,
    );
    fireEvent.error(screen.getByRole('img', { name: /Anteprima/ }));
    expect(screen.queryByRole('img', { name: /Anteprima/ })).toBeNull();
    expect(box?.isConnected && /\bh-40\b/.test(box.className)).toBe(true);
    expect(items().map((item) => item.textContent)).toEqual(['prova.png 3,1 MB']);
  });

  it('shows several files one under the other, and a PDF by its name, kind and size', () => {
    renderCard({
      approval: withFiles([PHOTO, PDF, { ...PHOTO, name: 'due.webp', mime: 'image/webp' }]),
    });
    expect(items().map((item) => item.textContent)).toEqual([
      'prova.png 3,1 MB',
      'nota.pdf Documento · 2,0 KB',
      'due.webp 3,1 MB',
    ]);
    const pictures = screen.getAllByRole('img', { name: /Anteprima/ });
    expect(pictures.map((picture) => picture.getAttribute('src'))).toEqual([
      '/api/approvals/t%201/files/0',
      '/api/approvals/t%201/files/2',
    ]);
    // Smaller: two leave the answers on a phone's screen (e2e/approval-files.spec.ts).
    expect(pictures[0]?.parentElement?.className).toMatch(/\bh-24\b/);
  });

  it('says what a file is by its content, and draws none that is no picture of the four', () => {
    renderCard({
      approval: withFiles([
        { ...PHOTO, mime: 'text/html' },
        { ...PHOTO, mime: 'image/svg+xml' },
      ]),
    });
    expect(screen.queryByRole('img', { name: /Anteprima/ })).toBeNull();
    expect(items().map((item) => item.textContent)).toEqual([
      'prova.png Pagina web · 3,1 MB',
      'prova.png Immagine · 3,1 MB',
    ]);
  });

  it('tells apart the files of two arguments', () => {
    renderCard({
      approval: withFiles([{ ...PHOTO, arg: 'front' }, { ...PHOTO, arg: 'front' }, PDF]),
    });
    const terms = Array.from(screen.getByTestId('approval-args').querySelectorAll('dt'));
    expect(terms.slice(-2).map((term) => term.textContent)).toEqual(['File (front)', 'Allegati']);
    expect(
      screen
        .getAllByRole('img', { name: /Anteprima/ })
        .at(1)
        ?.getAttribute('src'),
    ).toBe('/api/approvals/t%201/files/1');
  });

  it('calls them a file when their argument has no word, and only then', () => {
    renderCard({ approval: withFiles([{ ...PHOTO, arg: 'photo' }]) });
    const terms = Array.from(screen.getByTestId('approval-args').querySelectorAll('dt'));
    expect(terms.at(-1)?.textContent).toBe('File');
  });

  it('shows the files of a call with no other value, and in English', async () => {
    await act(() => i18n.changeLanguage('en'));
    const approval = withFiles([PHOTO]);
    const params = { ...approval.presentation?.params, args: '' };
    renderCard({
      approval: { ...approval, presentation: { key: 'approval.gateway.mutation', params } },
    });
    expect(screen.getByRole('img', { name: 'Preview of prova.png' })).toBeTruthy();
    expect(items().map((item) => item.textContent)).toEqual(['prova.png 3.1 MB']);
  });

  it('keeps the files while the text is corrected', async () => {
    renderCard({ approval: withFiles([PHOTO]) });
    fireEvent.click(screen.getByRole('button', { name: 'Modifica' }));
    expect(await screen.findByRole('textbox', { name: 'Oggetto' })).toBeTruthy();
    expect(items().map((item) => item.textContent)).toEqual(['prova.png 3,1 MB']);
  });

  it('asks for no picture once the card is closed', () => {
    renderCard({ approval: withFiles([PHOTO], { terminal: true }) });
    expect(screen.queryByRole('img', { name: /Anteprima/ })).toBeNull();
    expect(items().map((item) => item.textContent)).toEqual(['prova.png 3,1 MB']);
  });

  it.each(['', '{}', '[1]', '[{"name":"a.png"}]', '[]'])(
    'shows the server question when its list reads %j, rather than hide a file',
    (files) => {
      renderCard({ approval: withFiles(files) });
      expect(screen.queryByTestId('approval-args')).toBeNull();
      expect(screen.getByText('Approve?')).toBeTruthy();
    },
  );
});
