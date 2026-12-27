import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../../i18n/i18n';
import { DeviceList } from '../DeviceList';
import { offerWasRefused } from '../pushMemory';
import type { PushDevice } from '../pushApi';
import { keptDeviceId, readPushSupport, turnOffPush, type PushSupport } from '../pushDevice';
import { PUSH_SUPPORT_KEY } from '../usePushSupport';

vi.mock('../pushDevice', () => ({
  readPushSupport: vi.fn(),
  turnOffPush: vi.fn(),
  keptDeviceId: vi.fn(),
}));

const NOW = new Date('2026-12-27T12:00:00');
const PHONE: PushDevice = { id: 'phone', name: 'Chrome · Android' };
const COMPUTER: PushDevice = { id: 'computer', name: 'Edge · Windows' };
const QUESTION =
  'Non riceverà più notifiche. Chi ha quel dispositivo resta collegato ad Aura: per scollegarlo cambia la password in Sicurezza.';

/** The server's list, which a removal shortens; each write it was asked for. */
function serve(
  devices: readonly PushDevice[],
  answers: { key?: number; list?: number; remove?: number } = {},
) {
  let kept = devices;
  const writes: string[] = [];
  let reads = 0;
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const answer = (status: number, body: unknown) =>
        Promise.resolve(new Response(status === 204 ? null : JSON.stringify(body), { status }));
      if (url === '/api/push/key') return answer(answers.key ?? 200, { publicKey: 'BKey' });
      if (init?.method === undefined) {
        reads += 1;
        return answer(answers.list ?? 200, { devices: kept });
      }
      writes.push(`${init.method} ${url}`);
      const status = answers.remove ?? 204;
      if (status === 204) kept = kept.filter((device) => !url.endsWith(`/${device.id}`));
      return answer(status, {});
    }),
  );
  return {
    writes,
    reads: () => reads,
    keep: (next: readonly PushDevice[]) => {
      kept = next;
    },
  };
}

function draw() {
  // As the cockpit's own client: nothing is read again on focus unless it asks for it.
  const client = new QueryClient({ defaultOptions: { queries: { refetchOnWindowFocus: false } } });
  const view = render(
    <QueryClientProvider client={client}>
      <DeviceList />
    </QueryClientProvider>,
  );
  return { client, ...view };
}

const list = () => screen.findByRole('region', { name: 'Dispositivi che ricevono le notifiche' });
const rows = async () => within(await list()).getAllByRole('listitem');
const removes = (name: string) => screen.findByRole('button', { name: `Rimuovi ${name}` });

describe('DeviceList', () => {
  beforeEach(async () => {
    vi.resetAllMocks();
    localStorage.clear();
    vi.useFakeTimers({ toFake: ['Date'], now: NOW });
    vi.mocked(readPushSupport).mockResolvedValue('on');
    vi.mocked(keptDeviceId).mockReturnValue('computer');
    await i18n.changeLanguage('it');
  });

  afterEach(async () => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    await i18n.changeLanguage('en');
  });

  it('puts this device first and marks it, the others in the order they came', async () => {
    serve([PHONE, { id: 'tablet', name: 'Safari · iPad' }, COMPUTER]);
    draw();
    const texts = (await rows()).map((row) => row.textContent);
    expect(texts).toEqual([
      expect.stringContaining('Edge · Windows'),
      expect.stringContaining('Chrome · Android'),
      expect.stringContaining('Safari · iPad'),
    ]);
    expect(texts[0]).toContain('Questo dispositivo');
    expect(screen.getAllByText(/Questo dispositivo/)).toHaveLength(1);
  });

  it('says when each was reached, or since when it does not answer', async () => {
    const reachedAt = new Date('2026-12-27T09:30:00').toISOString();
    serve([
      { ...PHONE, reachedAt },
      { id: 'b', name: 'Firefox · Linux' },
      { id: 'c', name: '', reachedAt, failingSince: new Date('2026-12-26T18:05:00').toISOString() },
      {
        id: 'd',
        name: 'Safari · iPhone',
        reachedAt: new Date('2026-12-21T08:00:00').toISOString(),
      },
    ]);
    draw();
    const [phone, never, failing, older] = await rows();
    expect(phone).toHaveTextContent('Raggiunto oggi, 09:30');
    expect(never).toHaveTextContent('Mai raggiunto');
    expect(failing).toHaveTextContent('Dispositivo senza nome');
    expect(failing).toHaveTextContent('Non risponde da ieri, 18:05');
    expect(failing).not.toHaveTextContent('Raggiunto');
    expect(older).toHaveTextContent('Raggiunto lunedì 21 dic, 08:00');
  });

  it('asks before another device goes, and leaves it on a no', async () => {
    const server = serve([COMPUTER, PHONE]);
    draw();
    fireEvent.click(await removes('Chrome · Android'));
    const question = await screen.findByRole('dialog', { name: 'Rimuovi Chrome · Android' });
    expect(question).toHaveTextContent(QUESTION);
    expect(server.writes).toEqual([]);
    fireEvent.click(within(question).getByRole('button', { name: 'Annulla' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(server.writes).toEqual([]);

    fireEvent.click(await removes('Chrome · Android'));
    fireEvent.click(
      within(await screen.findByRole('dialog')).getByRole('button', { name: 'Rimuovi' }),
    );
    await waitFor(async () => {
      expect(await rows()).toHaveLength(1);
    });
    expect(server.writes).toEqual(['DELETE /api/push/devices/phone']);
    expect(turnOffPush).not.toHaveBeenCalled();
    expect(offerWasRefused()).toBe(false);
  });

  it('turns this device off at once, as its switch does', async () => {
    const server = serve([COMPUTER, PHONE]);
    vi.mocked(turnOffPush).mockImplementation(() => {
      server.keep([PHONE]);
      vi.mocked(readPushSupport).mockResolvedValue('ready');
      return Promise.resolve();
    });
    const { client } = draw();
    fireEvent.click(await removes('Edge · Windows'));
    expect(screen.queryByRole('dialog')).toBeNull();
    await waitFor(async () => {
      expect(await rows()).toHaveLength(1);
    });
    expect(turnOffPush).toHaveBeenCalledOnce();
    expect(server.writes).toEqual([]);
    expect(client.getQueryData<PushSupport>(PUSH_SUPPORT_KEY)).toBe('ready');
    expect(offerWasRefused()).toBe(true);
  });

  it('takes a removed row off at once, whatever the list then answers, and keeps the focus', async () => {
    const answers = { list: 200 };
    serve([COMPUTER, PHONE], answers);
    draw();
    const phone = await removes('Chrome · Android');
    answers.list = 500;
    fireEvent.click(phone);
    fireEvent.click(
      within(await screen.findByRole('dialog')).getByRole('button', { name: 'Rimuovi' }),
    );
    await waitFor(async () => {
      expect(await rows()).toHaveLength(1);
    });
    expect((await rows())[0]).toHaveTextContent('Edge · Windows');
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(
      screen.getByRole('list', { name: 'Dispositivi che ricevono le notifiche' }),
    ).toHaveFocus();
  });

  // The welcome is on its way when the switch turns on, and its answer is part of the row.
  it('is read again a few seconds after this device is on, and once', async () => {
    vi.useFakeTimers({
      toFake: ['Date', 'setTimeout', 'clearTimeout'],
      now: NOW,
      shouldAdvanceTime: true,
    });
    const server = serve([COMPUTER]);
    draw();
    expect((await rows())[0]).toHaveTextContent('Mai raggiunto');
    server.keep([{ ...COMPUTER, reachedAt: NOW.toISOString() }]);
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect((await rows())[0]).toHaveTextContent('Raggiunto oggi, 12:00');
    const reads = server.reads();
    await act(() => vi.advanceTimersByTimeAsync(60_000));
    expect(server.reads()).toBe(reads);
  });

  it('is read again when the page comes back in front', async () => {
    const server = serve([PHONE]);
    draw();
    expect(await rows()).toHaveLength(1);
    server.keep([PHONE, COMPUTER]);
    window.dispatchEvent(new Event('visibilitychange'));
    await waitFor(async () => {
      expect(await rows()).toHaveLength(2);
    });
  });

  it('says when a device could not be removed, and keeps it', async () => {
    serve([PHONE], { remove: 500 });
    draw();
    fireEvent.click(await removes('Chrome · Android'));
    fireEvent.click(
      within(await screen.findByRole('dialog')).getByRole('button', { name: 'Rimuovi' }),
    );
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Non sono riuscita a salvare. Riprova.',
    );
    expect(await rows()).toHaveLength(1);
  });

  it('is read again when this device is turned on', async () => {
    vi.mocked(readPushSupport).mockResolvedValue('ready');
    const server = serve([PHONE]);
    const { client } = draw();
    expect(await rows()).toHaveLength(1);
    server.keep([PHONE, COMPUTER]);
    act(() => {
      client.setQueryData<PushSupport>(PUSH_SUPPORT_KEY, 'on');
    });
    await waitFor(async () => {
      expect(await rows()).toHaveLength(2);
    });
    expect((await rows())[0]).toHaveTextContent('Questo dispositivo');
  });

  // A computer whose own notifications cannot work, or cannot be read, still takes a lost phone off.
  it.each(['address', 'unread'] as const)('is there when this device is %s', async (state) => {
    if (state === 'address') vi.mocked(readPushSupport).mockResolvedValue('address');
    else vi.mocked(readPushSupport).mockRejectedValue(new Error('HTTP 500'));
    serve([PHONE]);
    draw();
    expect(await removes('Chrome · Android')).toBeEnabled();
  });

  it('draws nothing for an empty list, and asks for none of a server that sends nothing', async () => {
    const server = serve([]);
    const { container, unmount } = draw();
    await waitFor(() => {
      expect(server.reads()).toBe(1);
    });
    await act(() => Promise.resolve());
    expect(container).toBeEmptyDOMElement();
    unmount();

    const none = serve([PHONE], { key: 503 });
    const { container: other } = draw();
    await waitFor(() => {
      expect(fetch).toHaveBeenCalled();
    });
    await act(() => Promise.resolve());
    expect(other).toBeEmptyDOMElement();
    expect(none.reads()).toBe(0);
  });

  it('says when it cannot be read', async () => {
    serve([], { list: 500 });
    draw();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      "Non riesco a leggere l'elenco dei dispositivi.",
    );
  });
});
