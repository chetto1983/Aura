import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../../i18n/i18n';
import { serveSettings } from '../../../test/settingsServer';
import { NotificationsPage } from '../NotificationsPage';
import { readPushSupport } from '../pushDevice';

// Everything about being told, on one page. Each part has its own tests.

vi.mock('../pushDevice', () => ({
  readPushSupport: vi.fn(),
  turnOffPush: vi.fn(),
  keptDeviceId: () => 'here',
}));

const ANSWERS = {
  '/api/push/key': { publicKey: 'BKey' },
  '/api/push/devices': { devices: [{ id: 'here', name: 'Chrome · Android' }] },
  '/api/mail-alert': { enabled: true, sentence: '', memory: false, documents: false },
  '/api/profile': { name: 'Ada', defaultNotify: 'telegram' },
  '/api/quiet-hours': { start: '22:00', end: '07:00' },
  '/api/settings/remote-access': { enabled: false, phase: 'disabled' },
};

function draw(answers: Parameters<typeof serveSettings>[0] = ANSWERS, isAdmin = false) {
  const { asked } = serveSettings({ ...answers });
  const open = vi.fn();
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <NotificationsPage isAdmin={isAdmin} onOpen={open} />
    </QueryClientProvider>,
  );
  return { asked, open };
}

const card = (name: string) => screen.findByRole('region', { name });

describe('NotificationsPage', () => {
  beforeEach(() => {
    vi.mocked(readPushSupport).mockResolvedValue('on');
  });

  afterEach(async () => {
    vi.unstubAllGlobals();
    await i18n.changeLanguage('en');
  });

  it('holds this device, what tells the person and when, in this order', async () => {
    await i18n.changeLanguage('it');
    draw();
    await screen.findByRole('switch', { name: 'Non disturbare' });
    await screen.findByRole('switch', { name: 'Notifiche su questo dispositivo' });
    await screen.findByRole('switch', { name: 'Mail importanti' });
    expect(screen.getAllByRole('switch').map((toggle) => toggle.closest('label'))).toEqual(
      ['Notifiche su questo dispositivo', 'Mail importanti', 'Non disturbare'].map((name) =>
        screen.getByText(name).closest('label'),
      ),
    );
    await card('Dispositivi che ricevono le notifiche');
    expect(screen.getAllByRole('heading', { level: 2 }).map((title) => title.textContent)).toEqual([
      'Dispositivi che ricevono le notifiche',
      'Che cosa ti avvisa',
      'Quando',
    ]);
    const what = await card('Che cosa ti avvisa');
    expect(within(what).getByText('Aura aspetta una tua risposta')).toBeInTheDocument();
    expect(within(what).getByText('Sempre')).toBeInTheDocument();
    expect(within(await card('Quando')).getByLabelText('Dalle')).toHaveValue('22:00');
  });

  it('opens which mail matters, and the channel with the one in use beside it', async () => {
    const { open } = draw();
    const words = screen.getByRole('button', { name: 'Which mail matters' });
    await waitFor(() => {
      expect(words).toBeEnabled();
    });
    fireEvent.click(words);
    const channel = screen.getByRole('button', { name: 'Reminders and results' });
    await waitFor(() => {
      expect(channel).toHaveAccessibleDescription('Telegram');
    });
    fireEvent.click(channel);
    expect(open.mock.calls).toEqual([['mail-alerts'], ['reminders']]);
  });

  it('is whole while nothing can be read but what needs no read', async () => {
    draw({
      '/api/push/key': 503,
      '/api/mail-alert': 503,
      '/api/profile': 500,
      '/api/quiet-hours': 503,
    });
    await waitFor(() => {
      expect(fetch).toHaveBeenCalledTimes(4);
    });
    await waitFor(() => {
      expect(screen.queryByRole('switch')).toBeNull();
    });
    expect(screen.queryByText('When')).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByRole('button', { name: 'Reminders and results' })).toBeInTheDocument();
  });

  it('sends an admin to remote access from an address without notifications, never a member', async () => {
    vi.mocked(readPushSupport).mockResolvedValue('address');
    const { open } = draw(ANSWERS, true);
    fireEvent.click(await screen.findByRole('button', { name: 'Remote access' }));
    expect(open).toHaveBeenCalledExactlyOnceWith('remote-access');
  });

  it('asks nothing of an admin for a member', async () => {
    vi.mocked(readPushSupport).mockResolvedValue('address');
    const { asked } = draw();
    expect(await screen.findByText(/remote access address/)).toBeInTheDocument();
    expect(asked.some((path) => path.includes('/api/settings'))).toBe(false);
  });
});
