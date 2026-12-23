import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../../i18n/i18n';
import { goOffline, goOnline } from '../../../test/settingsServer';
import { DeviceNotificationsSection } from '../DeviceNotificationsSection';
import { readPushSupport, turnOffPush, turnOnPush, type PushSupport } from '../pushDevice';

vi.mock('../pushDevice', () => ({
  readPushSupport: vi.fn(),
  turnOnPush: vi.fn(),
  turnOffPush: vi.fn(),
}));

const NAME = 'Notifiche su questo dispositivo';

/** The key the server answers with, and whether remote access is on. */
function serve({ key = 200, remoteAccess = true }: { key?: number; remoteAccess?: boolean } = {}) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      const remote = url === '/api/settings/remote-access';
      const body = remote
        ? { enabled: remoteAccess, phase: remoteAccess ? 'healthy' : 'disabled' }
        : { publicKey: 'BKey' };
      return Promise.resolve(new Response(JSON.stringify(body), { status: remote ? 200 : key }));
    }),
  );
}

function draw(onOpenRemoteAccess: (() => void) | null = null) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <DeviceNotificationsSection onOpenRemoteAccess={onOpenRemoteAccess} />
    </QueryClientProvider>,
  );
}

const toggle = () => screen.findByRole('switch', { name: NAME });

describe('DeviceNotificationsSection', () => {
  beforeEach(async () => {
    vi.resetAllMocks();
    serve();
    await i18n.changeLanguage('it');
  });

  afterEach(async () => {
    vi.unstubAllGlobals();
    goOnline();
    await i18n.changeLanguage('en');
  });

  it('turns the device on and off', async () => {
    vi.mocked(readPushSupport).mockResolvedValueOnce('ready').mockResolvedValue('on');
    vi.mocked(turnOnPush).mockResolvedValue('on');
    draw();
    expect(await toggle()).not.toBeChecked();
    fireEvent.click(await toggle());
    await waitFor(async () => {
      expect(await toggle()).toBeChecked();
    });
    vi.mocked(readPushSupport).mockResolvedValue('ready');
    vi.mocked(turnOffPush).mockResolvedValue();
    await waitFor(async () => {
      expect(await toggle()).toBeEnabled();
    });
    fireEvent.click(await toggle());
    await waitFor(async () => {
      expect(await toggle()).not.toBeChecked();
    });
    expect(turnOnPush).toHaveBeenCalledOnce();
    expect(turnOffPush).toHaveBeenCalledOnce();
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('says that it is off in a box, whose button turns it on inside the press', async () => {
    let answer: (support: PushSupport) => void = () => undefined;
    vi.mocked(readPushSupport).mockResolvedValue('ready');
    vi.mocked(turnOnPush).mockReturnValue(
      new Promise((resolve) => {
        answer = resolve;
      }),
    );
    draw();
    expect(await screen.findByText('Aura non può avvisarti quando è chiusa.')).toBeInTheDocument();
    const accept = screen.getByRole('button', { name: 'Attiva' });
    const asked = vi.mocked(fetch).mock.calls.length;
    fireEvent.click(accept);
    // Only promises already settled stand between the press and the question: no request, no timer.
    await act(async () => {
      for (let turn = 0; turn < 10; turn += 1) await Promise.resolve();
    });
    expect(turnOnPush).toHaveBeenCalledOnce();
    expect(fetch).toHaveBeenCalledTimes(asked);
    await waitFor(() => {
      expect(accept).toBeDisabled();
    });
    expect(await toggle()).toBeDisabled();

    act(() => {
      answer('on');
    });
    await waitFor(async () => {
      expect(await toggle()).toBeChecked();
    });
    expect(screen.queryByRole('button', { name: 'Attiva' })).toBeNull();
    expect(screen.queryByText('Aura non può avvisarti quando è chiusa.')).toBeNull();
    // The button is gone: the focus goes to what it turned on.
    expect(await toggle()).toHaveFocus();
  });

  it('is off, and not to be pressed, until the browser and the server said yes', async () => {
    let answer: (support: PushSupport) => void = () => undefined;
    vi.mocked(readPushSupport).mockResolvedValue('ready');
    vi.mocked(turnOnPush).mockReturnValue(
      new Promise((resolve) => {
        answer = resolve;
      }),
    );
    draw();
    fireEvent.click(await toggle());
    await waitFor(async () => {
      expect(await toggle()).toBeDisabled();
    });
    expect(await toggle()).not.toBeChecked();
    act(() => {
      answer('ready');
    });
    expect(await screen.findByText(/chiusa senza una risposta/)).toBeInTheDocument();
    expect(await toggle()).toBeEnabled();
    expect(await toggle()).not.toBeChecked();
  });

  it('says a refusal by the server and stays off', async () => {
    vi.mocked(readPushSupport).mockResolvedValue('ready');
    vi.mocked(turnOnPush).mockRejectedValue(new Error('HTTP 400'));
    draw();
    fireEvent.click(await toggle());
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Non sono riuscita a salvare. Riprova.',
    );
    expect(await toggle()).not.toBeChecked();
  });

  it('says a press made offline at once, in place of waiting for the network', async () => {
    vi.mocked(readPushSupport).mockResolvedValue('ready');
    vi.mocked(turnOnPush).mockRejectedValue(new TypeError('Failed to fetch'));
    draw();
    await toggle();
    goOffline();
    fireEvent.click(await toggle());
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(await toggle()).not.toBeChecked();
    expect(await toggle()).toBeEnabled();
  });

  it('stays on when the server could not forget the device', async () => {
    vi.mocked(readPushSupport).mockResolvedValue('on');
    vi.mocked(turnOffPush).mockRejectedValue(new Error('HTTP 500'));
    draw();
    fireEvent.click(await toggle());
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(await toggle()).toBeChecked();
  });

  it.each([
    [
      'address',
      "Da questo indirizzo il navigatore non permette le notifiche. Apri Aura dall'indirizzo di accesso remoto.",
    ],
    [
      'home-screen',
      'Su iPhone aggiungi prima Aura alla schermata Home: Condividi, poi Aggiungi alla schermata Home.',
    ],
    ['unsupported', 'Questo navigatore non può ricevere le notifiche.'],
  ] as const)('replaces the switch by one sentence: %s', async (support, sentence) => {
    vi.mocked(readPushSupport).mockResolvedValue(support);
    draw();
    expect(await screen.findByText(sentence)).toBeInTheDocument();
    expect(screen.queryByRole('switch')).toBeNull();
    expect(screen.queryByRole('button')).toBeNull();
  });

  it.each([
    [
      'Chrome',
      'Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 Chrome/159.0 Mobile Safari/537.36',
    ],
    [
      'Samsung Internet',
      'Mozilla/5.0 (Linux; Android 10; K) SamsungBrowser/30.0 Chrome/146.0 Safari/537.36',
    ],
    ['Edge', 'Mozilla/5.0 (Windows NT 10.0) Chrome/159.0 Safari/537.36 Edg/159.0'],
    ['Firefox', 'Mozilla/5.0 (Android 16; Mobile; rv:160.0) Gecko/160.0 Firefox/160.0'],
    ['Safari', 'Mozilla/5.0 (iPhone; CPU iPhone OS 26_0) Version/26.0 Mobile Safari/604.1'],
  ])('says where %s is unblocked', async (browser, agent) => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(agent);
    vi.mocked(readPushSupport).mockResolvedValue('blocked');
    draw();
    expect(
      await screen.findByText(
        `Le notifiche di Aura sono bloccate. Accendile per ${browser} nelle impostazioni del telefono, e per questo sito nelle impostazioni di ${browser}.`,
      ),
    ).toBeInTheDocument();
    expect(screen.queryByRole('switch')).toBeNull();
    vi.restoreAllMocks();
  });

  it('links remote access from the address sentence only while it is off', async () => {
    vi.mocked(readPushSupport).mockResolvedValue('address');
    serve({ remoteAccess: false });
    const open = vi.fn();
    const { unmount } = draw(open);
    fireEvent.click(await screen.findByRole('button', { name: i18n.t('remoteAccess.heading') }));
    expect(open).toHaveBeenCalledOnce();
    unmount();

    serve({ remoteAccess: true });
    draw(open);
    await screen.findByText(/non permette le notifiche/);
    await waitFor(() => {
      expect(fetch).toHaveBeenCalledWith('/api/settings/remote-access', expect.anything());
    });
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('keeps the switch when a later read fails', async () => {
    vi.mocked(readPushSupport).mockResolvedValueOnce('on').mockRejectedValue(new Error('offline'));
    draw();
    expect(await toggle()).toBeChecked();
    window.dispatchEvent(new Event('visibilitychange'));
    await waitFor(() => {
      expect(readPushSupport).toHaveBeenCalledTimes(2);
    });
    await act(() => Promise.resolve());
    expect(await toggle()).toBeChecked();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('draws nothing on a server that sends none, and says when it cannot read', async () => {
    serve({ key: 503 });
    const { container, unmount } = draw();
    await waitFor(() => {
      expect(fetch).toHaveBeenCalled();
    });
    expect(container).toBeEmptyDOMElement();
    expect(readPushSupport).not.toHaveBeenCalled();
    unmount();
    serve({ key: 500 });
    draw();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Non riesco a leggere le notifiche di questo dispositivo.',
    );
    expect(screen.queryByRole('switch')).toBeNull();
  });
});
