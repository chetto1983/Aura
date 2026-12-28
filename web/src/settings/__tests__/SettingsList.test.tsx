import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import { serveSettings } from '../../test/settingsServer';
import { setThemeChoice } from '../../theme/applyTheme';
import type { PushSupport } from '../notifications/pushDevice';
import { SettingsList } from '../SettingsList';

const device = vi.hoisted(() => ({ read: vi.fn() }));
vi.mock('../notifications/pushDevice', () => ({ readPushSupport: device.read }));

const ADMIN = ['identity.create', 'agent.run'];
const MEMBER = ['agent.run', 'governance.write'];

const ANSWERS = {
  '/api/auth/config': { provider: 'authula' },
  '/api/push/key': { publicKey: 'BKey' },
  '/api/profile': { name: 'Ada' },
  '/api/settings': {
    restart_required: false,
    settings: [{ key: 'AURA_LLM_PROVIDER', value: 'anthropic' }],
  },
  '/api/admin/identities': { identities: [{ id: 'a' }, { id: 'b' }] },
};

function draw(capabilities: readonly string[], answers: Parameters<typeof serveSettings>[0]) {
  const server = serveSettings({ ...answers });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  // As in the cockpit, where PasswordChangeGate has read /api/me before any page mounts.
  client.setQueryData(['me'], { identity_id: 'me', capabilities });
  const open = vi.fn();
  render(
    <QueryClientProvider client={client}>
      <SettingsList current={undefined} onOpen={open} />
    </QueryClientProvider>,
  );
  return { ...server, client, open };
}

const labels = () =>
  within(screen.getByRole('navigation', { name: 'Settings' }))
    .getAllByRole('button')
    .map((row) => row.querySelector('[data-slot=item-title]')?.textContent);
const row = (name: string) => screen.getByRole('button', { name });

const PERSONAL = [
  'Notifications',
  'Appearance and language',
  'Your profile',
  'Mail and calendar',
  "Aura's permissions",
  'Shared links',
];
const ADMINISTRATION = [
  'Models',
  'Spending and limits',
  'People',
  'Telegram',
  'Remote access',
  'Services',
  'Modules',
];

// The first render of the file, on a busy worker pool, outlasts waitFor's default 1 s.
const BUSY = { timeout: 8_000 };

describe('SettingsList', { timeout: 15_000 }, () => {
  beforeEach(() => {
    device.read.mockReset();
    device.read.mockResolvedValue('on');
  });

  afterEach(async () => {
    vi.unstubAllGlobals();
    setThemeChoice('dark');
    localStorage.clear();
    await i18n.changeLanguage('en');
  });

  it('gives an admin fourteen rows in two groups, and says the state of the ones it knows', async () => {
    draw(ADMIN, ANSWERS);
    await waitFor(() => {
      expect(labels()).toEqual([...PERSONAL, 'Security', ...ADMINISTRATION]);
    }, BUSY);
    expect(screen.getByRole('list', { name: 'For you' })).toBeInTheDocument();
    expect(screen.getByRole('list', { name: 'Administration' })).toBeInTheDocument();
    await waitFor(() => {
      expect(row('Notifications')).toHaveAccessibleDescription('On');
      expect(row('Appearance and language')).toHaveAccessibleDescription('Dark');
      expect(row('Your profile')).toHaveAccessibleDescription('Ada');
      expect(row('Models')).toHaveAccessibleDescription('Claude');
      expect(row('People')).toHaveAccessibleDescription('2');
    }, BUSY);
    for (const name of ['Spending and limits', 'Remote access', 'Shared links', 'Services']) {
      expect(row(name)).toHaveAccessibleDescription('');
    }
  });

  it.each([
    ['openrouter', 'Online (OpenRouter)'],
    ['llamacpp', "On Aura's computer"],
  ])('says where the models run for %s in plain words', async (provider, words) => {
    draw(ADMIN, {
      ...ANSWERS,
      '/api/settings': {
        settings: [{ key: 'AURA_LLM_PROVIDER', value: provider }],
      },
    });
    await waitFor(() => {
      expect(row('Models')).toHaveAccessibleDescription(words);
    }, BUSY);
  });

  it('gives a member the eight rows of their own, asking nothing of an admin', async () => {
    const { asked } = draw(MEMBER, ANSWERS);
    await waitFor(() => {
      expect(labels()).toEqual([...PERSONAL, 'Security', 'Spending and limits']);
    });
    await waitFor(() => {
      expect(row('Your profile')).toHaveAccessibleDescription('Ada');
    });
    expect(screen.queryByText('Administration')).toBeNull();
    expect(
      asked.filter((path) => path.includes('/api/settings') || path.includes('/api/admin')),
    ).toEqual([]);
  });

  it('leaves Security out where Aura does not sign in through Authula', async () => {
    const { client } = draw(ADMIN, { ...ANSWERS, '/api/auth/config': 404 });
    await waitFor(() => {
      expect(client.getQueryState(['auth', 'config'])?.status).toBe('success');
    });
    expect(labels()).toEqual([...PERSONAL, ...ADMINISTRATION]);
  });

  it('asks neither the spend, nor remote access, nor the links', async () => {
    const { asked } = draw(ADMIN, ANSWERS);
    await waitFor(() => {
      expect(row('People')).toHaveAccessibleDescription('2');
    });
    expect([...new Set(asked)].sort()).toEqual([
      'GET /api/admin/identities',
      'GET /api/auth/config',
      'GET /api/profile',
      'GET /api/push/key',
      'GET /api/settings',
    ]);
  });

  it('is there before any answer, and opens a row', () => {
    const { open } = draw(ADMIN, ANSWERS);
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise(() => undefined)),
    );
    expect(labels()).toEqual([...PERSONAL, ...ADMINISTRATION]);
    fireEvent.click(row('Your profile'));
    expect(open).toHaveBeenCalledExactlyOnceWith('profile');
  });

  it('says no state and no error for a read that failed', async () => {
    const { client } = draw(ADMIN, {
      '/api/auth/config': 500,
      '/api/push/key': 500,
      '/api/profile': 500,
      '/api/settings': 500,
      '/api/admin/identities': 500,
    });
    await waitFor(() => {
      expect(client.isFetching()).toBe(0);
    });
    for (const name of ['Notifications', 'Your profile', 'Models', 'People']) {
      expect(row(name)).toHaveAccessibleDescription('');
    }
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it.each([
    ['on', 'Attive'],
    ['ready', 'Spente'],
    ['blocked', 'Bloccate'],
    ['address', 'Non disponibili qui'],
    ['home-screen', 'Non disponibili qui'],
    ['unsupported', 'Non disponibili qui'],
  ] as [PushSupport, string][])('says a device that is %s as %s', async (support, state) => {
    await i18n.changeLanguage('it');
    device.read.mockResolvedValue(support);
    draw(MEMBER, ANSWERS);
    await waitFor(() => {
      expect(row('Notifiche')).toHaveAccessibleDescription(state);
    });
  });

  it.each([
    ['light', 'Chiaro'],
    ['dark', 'Scuro'],
    ['system', 'Automatico'],
  ] as const)('says the colours chosen, %s, as %s, as soon as they are', async (choice, state) => {
    await i18n.changeLanguage('it');
    draw(MEMBER, ANSWERS);
    act(() => {
      setThemeChoice(choice);
    });
    expect(row('Aspetto e lingua')).toHaveAccessibleDescription(state);
  });

  it('says nothing of notifications on a server that sends none', async () => {
    const { client } = draw(MEMBER, { ...ANSWERS, '/api/push/key': 503 });
    await waitFor(() => {
      expect(client.isFetching()).toBe(0);
    });
    expect(row('Notifications')).toHaveAccessibleDescription('');
  });
});
