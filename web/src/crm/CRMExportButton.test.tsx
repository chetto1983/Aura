import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CRMExportButton } from './CRMExportButton';
import i18n from '@/i18n/i18n';

// The export reads a list of 60 contacts, 25 a page, at the fetch boundary. A page can be held
// until the test lets it go, fail, or hang until the stop aborts it, as a real fetch does.
const PEOPLE = Array.from({ length: 60 }, (_, index) => ({
  id: `p-${String(index)}`,
  attributes: {
    name: `[aura-misura] Contatto ${String(index + 1)}`,
    created_at: '2026-12-06T08:00:00.000000Z',
    updated_at: '2026-12-06T08:00:00.000000Z',
    custom_fields: {},
  },
}));

type Answer = 'ok' | 'fail' | 'hang' | Promise<void>;

function stubPages(answers: Readonly<Record<number, Answer>> = {}) {
  const pages: number[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      const at = Number(new URL(url, 'http://x').searchParams.get('page') ?? '1');
      pages.push(at);
      const answer = answers[at] ?? 'ok';
      if (answer === 'fail')
        return new Response(JSON.stringify({ error: 'crm_unreachable' }), { status: 502 });
      if (answer === 'hang')
        return new Promise<Response>((_, reject) => {
          init?.signal?.addEventListener('abort', () => {
            reject(new DOMException('stopped', 'AbortError'));
          });
        });
      if (answer !== 'ok') await answer;
      const items = PEOPLE.slice((at - 1) * 25, at * 25);
      return new Response(
        JSON.stringify({
          items,
          page: at,
          per_page: 25,
          total: PEOPLE.length,
          has_more: at * 25 < PEOPLE.length,
        }),
      );
    }),
  );
  return pages;
}

function stubDownload() {
  const blobs: Blob[] = [];
  vi.stubGlobal(
    'URL',
    Object.assign(URL, {
      createObjectURL: (blob: Blob) => {
        blobs.push(blob);
        return 'blob:x';
      },
      revokeObjectURL: () => undefined,
    }),
  );
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
  return blobs;
}

function renderExport() {
  render(
    <CRMExportButton entity="people" q="" sort="" filter={null} schema={{ custom_fields: {} }} />,
  );
  fireEvent.click(screen.getByRole('button', { name: 'Esporta' }));
}

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('CRMExportButton', () => {
  it('reads every page, saying how far it has come, then hands over every row', async () => {
    let release: () => void = () => undefined;
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    const pages = stubPages({ 3: held });
    const blobs = stubDownload();
    renderExport();
    expect(screen.getByText('Esportazione in corso…')).toBeTruthy();
    expect(await screen.findByText('Esportazione: 50 di 60')).toBeTruthy();
    expect(blobs).toHaveLength(0);
    release();
    await waitFor(() => {
      expect(blobs).toHaveLength(1);
    });
    const lines = (await blobs[0]?.text())?.trimEnd().split('\r\n') ?? [];
    expect(lines).toHaveLength(61);
    expect(lines.at(-1)).toContain('[aura-misura] Contatto 60');
    expect(pages).toEqual([1, 2, 3]);
  });

  it('stops on demand and hands over no file', async () => {
    const pages = stubPages({ 2: 'hang' });
    const blobs = stubDownload();
    renderExport();
    await screen.findByText('Esportazione: 25 di 60');
    fireEvent.click(screen.getByRole('button', { name: 'Ferma' }));
    expect(await screen.findByText('Esportazione fermata: nessun file.')).toBeTruthy();
    expect(blobs).toHaveLength(0);
    expect(pages).toEqual([1, 2]);
    expect(screen.getByRole('button', { name: 'Esporta' })).toBeTruthy();
  });

  it('names where a failed page stopped it', async () => {
    stubPages({ 2: 'fail' });
    const blobs = stubDownload();
    renderExport();
    expect(
      await screen.findByText(
        'Esportazione interrotta a 25 di 60: Il CRM non ha risposto. Riprova tra poco.',
      ),
    ).toBeTruthy();
    expect(blobs).toHaveLength(0);
  });
});
