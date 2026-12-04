import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import { SidecarStatus } from '../SidecarStatus';

function respond(status: number, body: unknown) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(JSON.stringify(body), {
        status,
        headers: { 'Content-Type': 'application/json' },
      }),
    ),
  );
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

function renderStatus() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <SidecarStatus />
    </QueryClientProvider>,
  );
}

const stt = (wanted: boolean, state: string, health = 'none') => ({
  name: 'aura-stt',
  backend: 'stt',
  wanted,
  state,
  health,
});

const LINES = {
  en: [
    [stt(false, 'stopped'), 'STT: cloud — local container stopped'],
    [stt(true, 'running', 'healthy'), 'STT: local — running'],
    [stt(true, 'starting', 'starting'), 'STT: local — starting'],
    [stt(true, 'running', 'unhealthy'), 'STT: local — running, not ready yet'],
    [stt(true, 'start_failed'), 'STT: local — did not start (restart Aura to try again)'],
    [stt(false, 'missing'), 'STT: cloud — container missing'],
    [stt(true, 'unknown'), 'STT: local — state unknown'],
  ],
  it: [
    [stt(false, 'stopped'), 'STT: cloud — container locale spento'],
    [stt(true, 'running', 'healthy'), 'STT: locale — attivo'],
    [stt(true, 'starting', 'starting'), 'STT: locale — avvio in corso'],
    [stt(true, 'running', 'unhealthy'), 'STT: locale — attivo, non ancora pronto'],
    [stt(true, 'start_failed'), 'STT: locale — non partito (riavvia Aura per riprovare)'],
    [stt(false, 'missing'), 'STT: cloud — container assente'],
    [stt(true, 'unknown'), 'STT: locale — stato sconosciuto'],
  ],
} as const;

describe('SidecarStatus', () => {
  afterEach(async () => {
    vi.unstubAllGlobals();
    await i18n.changeLanguage('en');
  });

  for (const lng of ['en', 'it'] as const) {
    for (const [sidecar, line] of LINES[lng]) {
      it(`${lng}: ${sidecar.state}${sidecar.wanted ? '' : ' (cloud)'} with health ${sidecar.health}`, async () => {
        await i18n.changeLanguage(lng);
        respond(200, { sidecars: [sidecar] });
        renderStatus();
        expect(await screen.findByText(line)).toBeTruthy();
      });
    }
  }

  for (const [lng, lines] of [
    ['en', ['STT: local — running', 'TTS: cloud — local container stopped']],
    ['it', ['STT: locale — attivo', 'TTS: locale — avvio in corso']],
  ] as const) {
    it(`${lng}: one line per sidecar, STT and TTS`, async () => {
      await i18n.changeLanguage(lng);
      const tts = {
        ...stt(lng === 'it', lng === 'it' ? 'starting' : 'stopped'),
        name: 'aura-tts',
        backend: 'tts',
      };
      respond(200, { sidecars: [stt(true, 'running', 'healthy'), tts] });
      renderStatus();
      const items = await screen.findAllByRole('listitem');
      expect(items.map((item) => item.textContent)).toEqual(lines);
    });
  }

  it('asks the admin route', async () => {
    const fetchMock = respond(200, { sidecars: [stt(true, 'running', 'healthy')] });
    renderStatus();
    await screen.findByText('STT: local — running');
    expect(fetchMock).toHaveBeenCalledWith('/api/admin/sidecars', expect.anything());
  });

  for (const status of [403, 503]) {
    it(`shows nothing on a ${String(status)}`, async () => {
      const fetchMock = respond(status, { error: 'sidecars not configured' });
      const { container } = renderStatus();
      await vi.waitFor(() => {
        expect(fetchMock).toHaveBeenCalled();
      });
      expect(container.textContent).toBe('');
    });
  }

  it('shows nothing when the answer carries no sidecars', async () => {
    const fetchMock = respond(200, { items: [] });
    const { container } = renderStatus();
    await vi.waitFor(() => {
      expect(fetchMock).toHaveBeenCalled();
    });
    expect(container.textContent).toBe('');
  });
});
