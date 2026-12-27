import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import i18n from '../../../i18n/i18n';
import {
  KEYS,
  LOCAL_BASE,
  STORED_KEY,
  TYPED_KEY,
  back,
  draw,
  json,
  question,
  radio,
  ready,
  restartButton,
  saveButton,
  serve,
  sidecar,
  stay,
  technical,
} from './servicesHarness';

/** The value a row of the view says, by its label. */
const value = (label: string) =>
  screen
    .getByText(label, { selector: '[data-slot=item-title]' })
    .closest('[data-slot=item]')
    ?.querySelector('[data-slot=item-value]')?.textContent;
const WAITING = 'A change is waiting for Aura to restart.';
const BY_HAND = 'Restart Aura on the computer that runs it.';
const otherURL = () => {
  technical();
  fireEvent.change(screen.getByLabelText('Embedding base URL'), {
    target: { value: 'http://other:8081' },
  });
};
const applyTheRoute = async () => {
  fireEvent.click(screen.getByRole('button', { name: 'Preview change' }));
  const card = await screen.findByRole('region', { name: 'What this change does' });
  fireEvent.click(within(card).getByRole('checkbox'));
  fireEvent.click(within(card).getByRole('button', { name: 'Apply and restart' }));
};
const typeKey = (typed: string) => {
  fireEvent.click(radio('Manual endpoint', 'Embedding backend route'));
  fireEvent.click(screen.getByRole('button', { name: 'Change: Endpoint API key' }));
  fireEvent.change(screen.getByLabelText('Endpoint API key', { exact: true }), {
    target: { value: typed },
  });
};
const MANUAL = { [KEYS.model]: 'emb/one', [KEYS.cloudURL]: 'https://emb.example' };

afterEach(async () => {
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

describe('ServicesPage, what runs', () => {
  it.each([
    ['running', true, 'healthy', 'Running'],
    ['running', true, 'none', 'Running'],
    ['running', true, 'starting', 'Starting'],
    ['running', true, 'unhealthy', 'Needs a look'],
    ['starting', true, 'starting', 'Starting'],
    ['stopped', true, 'none', 'Stopped'],
    ['stopped', false, 'none', 'Not needed: online is used'],
    ['missing', false, 'none', 'Not needed: online is used'],
    ['missing', true, 'none', 'Needs a look'],
    ['start_failed', true, 'none', 'Needs a look'],
    ['unknown', false, 'none', 'Needs a look'],
    ['paused-by-someone', false, 'none', 'Needs a look'],
  ])('says %s, wanted %s, health %s as "%s"', async (state, wanted, health, words) => {
    serve({ sidecars: [sidecar('stt', state, wanted, health), sidecar('tts', 'running')] });
    draw();
    await ready();
    await waitFor(() => {
      expect(value('Listening')).toBe(words);
    });
    expect(value('Voice')).toBe('Running');
  });

  it('says when the health could not be read, and never that it stopped', async () => {
    const server = serve();
    server.answer = (url) => (url.endsWith('sidecars') ? json({ error: 'down' }, 503) : undefined);
    draw();
    await ready();
    await waitFor(() => {
      expect(value('Listening')).toBe('Needs a look');
    });
    expect(screen.getAllByText("Couldn't read whether it is running.")).toHaveLength(2);
    expect(screen.queryByText('Stopped')).toBeNull();
  });

  it('says a service the daemon does not name needs a look', async () => {
    serve({ sidecars: [sidecar('tts', 'running')] });
    draw();
    await ready();
    await waitFor(() => {
      expect(value('Voice')).toBe('Running');
    });
    expect(value('Listening')).toBe('Needs a look');
  });

  it.each([
    [{}, true, "On Aura's computer", "On Aura's computer"],
    [{ [KEYS.model]: 'emb/one', [KEYS.decide]: 'liquid/d1' }, true, 'Online', 'Online'],
    [{ [KEYS.decide]: 'off' }, true, "On Aura's computer", 'Off'],
    [{}, false, "On Aura's computer", 'Off'],
  ])('says the route in use for %o', async (values, localDecider, search, documents) => {
    serve({ values, localDecider });
    draw();
    await ready();
    await waitFor(() => {
      expect(value('Sorting documents')).toBe(documents);
    });
    expect(value('Memory and search')).toBe(search);
  });

  it('says the route in use, not the one being edited', async () => {
    serve({ values: MANUAL });
    draw();
    await ready();
    technical();
    fireEvent.click(radio('Local', 'Embedding backend route'));
    expect(value('Memory and search')).toBe('Online');
  });
});

describe('ServicesPage, the technical card', () => {
  it('is closed, and holds the route, the space, the decision model and the names', async () => {
    serve();
    const { container } = draw();
    await ready();
    const card = screen.getByText('Technical details').closest('details');
    expect(card?.open).toBe(false);
    for (const inside of [
      screen.getByRole('radiogroup', { name: 'Embedding backend route', hidden: true }),
      screen.getByRole('radiogroup', { name: 'Decision model route', hidden: true }),
      screen.getByText('Embedding space'),
    ]) {
      expect(card).toContainElement(inside);
    }
    for (const key of [KEYS.localURL, KEYS.cloudURL, KEYS.model, KEYS.apiKey, KEYS.decide]) {
      expect(card).toHaveTextContent(`${key} · `);
    }
    expect(screen.queryByRole('button', { name: /^Reset /, hidden: true })).toBeNull();
    const outside = container.cloneNode(true) as HTMLElement;
    outside.querySelector('details')?.remove();
    expect(outside.textContent).not.toMatch(/AURA_|token|sidecar|embedding|routing/i);
  });

  it('keeps an unapplied route through Save and the re-read, and asks on leaving', async () => {
    const server = serve();
    const { router } = draw();
    await ready();
    otherURL();
    expect(saveButton()).toBeDisabled();
    await back(router);
    expect(question()).toBeInTheDocument();
    stay();

    fireEvent.click(radio('Off', 'Decision model route'));
    fireEvent.click(saveButton());
    expect(
      await screen.findByText('Saved. The new search route is still to be applied.'),
    ).toBeVisible();
    expect(server.puts).toEqual([[`/api/settings/${KEYS.decide}`, { value: 'off' }]]);
    expect(screen.getByLabelText('Embedding base URL')).toHaveValue('http://other:8081');
    expect(screen.getByRole('button', { name: 'Preview change' })).toBeVisible();
    await back(router);
    expect(question()).toBeInTheDocument();
  });

  it('does not ask after the route is applied, and offers one restart', async () => {
    const server = serve();
    const { router } = draw();
    await ready();
    otherURL();
    await applyTheRoute();
    expect(await screen.findByText(WAITING)).toBeVisible();
    expect(server.posts).toContain('/api/settings/embedding-route');
    expect(restartButton()).toHaveLength(1);
    expect(screen.getByLabelText('Embedding base URL')).toHaveValue('http://other:8081');
    expect(screen.queryByRole('button', { name: 'Preview change' })).toBeNull();
    await back(router);
    expect(question()).toBeNull();
  });

  it('keeps both edits when the second write is refused, then when the network is gone', async () => {
    const server = serve({ values: MANUAL });
    server.answer = (url) =>
      url.endsWith(KEYS.decide) ? json({ error: 'refused' }, 400) : undefined;
    const { container, router } = draw();
    await ready();
    technical();
    typeKey(TYPED_KEY);
    fireEvent.click(radio('Off', 'Decision model route'));
    fireEvent.click(saveButton());
    expect(await screen.findByRole('alert')).toHaveTextContent('refused');
    expect(screen.getByRole('alert')).not.toHaveTextContent(TYPED_KEY);
    expect(server.puts.map(([url]) => url)).toEqual([
      `/api/settings/${KEYS.apiKey}`,
      `/api/settings/${KEYS.decide}`,
    ]);
    expect(radio('Off', 'Decision model route')).toBeChecked();

    server.answer = () => Promise.reject(new TypeError('Failed to fetch'));
    fireEvent.click(saveButton());
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent('Failed to fetch');
    });
    expect(screen.getByRole('alert')).toHaveTextContent('Not everything is confirmed as saved');
    expect(radio('Off', 'Decision model route')).toBeChecked();
    await back(router);
    expect(question()).toBeInTheDocument();
    stay();

    server.answer = () => undefined;
    fireEvent.click(saveButton());
    expect(await screen.findByText('Saved.')).toBeVisible();
    expect(container.innerHTML).not.toContain(TYPED_KEY);
    expect(container.innerHTML).not.toContain(STORED_KEY);
    await back(router);
    expect(question()).toBeNull();
  });

  it('keeps the local address it shows on a route change', async () => {
    serve();
    draw();
    await ready();
    technical();
    expect(screen.getByLabelText('Embedding base URL')).toHaveValue(LOCAL_BASE);
  });
});

describe('ServicesPage, restarting', () => {
  const posted = (server: ReturnType<typeof serve>) =>
    server.posts.filter((url) => url === '/api/admin/restart');

  it('asks first, restarts once, and a second tap while it waits does nothing', async () => {
    const server = serve();
    server.answer = (url) =>
      url === '/api/admin/restart' ? new Promise<Response>(() => undefined) : undefined;
    draw();
    await ready();
    const row = () => screen.getByRole('button', { name: 'Restart Aura' });
    fireEvent.click(row());
    const asked = screen.getByRole('dialog', { name: 'Restart Aura' });
    expect(asked).toHaveTextContent('Aura stops for about a minute. Restart it now?');
    expect(posted(server)).toEqual([]);
    fireEvent.click(within(asked).getByRole('button', { name: 'Cancel' }));
    expect(posted(server)).toEqual([]);

    fireEvent.click(row());
    const confirm = screen.getByRole('button', { name: 'Restart' });
    fireEvent.click(confirm);
    fireEvent.click(confirm);
    expect(row()).toBeDisabled();
    fireEvent.click(row());
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(posted(server)).toHaveLength(1);
  });

  it('blocks the page while Aura comes back', async () => {
    serve();
    draw();
    await ready();
    fireEvent.click(screen.getByRole('button', { name: 'Restart Aura' }));
    fireEvent.click(screen.getByRole('button', { name: 'Restart' }));
    expect(await screen.findByRole('alertdialog', { name: 'Restarting Aura…' })).toBeTruthy();
  });

  it('has no row where Aura cannot restart itself, and says what to do', async () => {
    serve({ restartRequired: true, restartKeys: ['AURA_SOMETHING_ELSE'], restartSupported: false });
    draw();
    await ready();
    expect(restartButton()).toEqual([]);
    expect(screen.getByText(WAITING)).toBeVisible();
    expect(screen.getByText(BY_HAND)).toBeVisible();
    expect(document.body.textContent).not.toContain('AURA_SOMETHING_ELSE');
  });

  it('says a waiting change once, with the row as its only button', async () => {
    serve({ restartRequired: true, restartKeys: [KEYS.stt] });
    draw();
    await ready();
    expect(screen.getByText(WAITING)).toBeVisible();
    expect(screen.queryByText(BY_HAND)).toBeNull();
    expect(restartButton()).toHaveLength(1);
  });

  it('speaks Italian with the plain words', async () => {
    await i18n.changeLanguage('it');
    serve({ sidecars: [sidecar('stt', 'stopped', false), sidecar('tts', 'starting')] });
    draw();
    await screen.findByText('Memoria e ricerca');
    await waitFor(() => {
      expect(value('Ascolto')).toBe('Non serve: si usa in rete');
    });
    expect(value('Voce')).toBe('Si sta avviando');
    expect(value('Smistamento dei documenti')).toBe('Sul computer di Aura');
    fireEvent.click(screen.getByRole('button', { name: 'Riavvia Aura' }));
    expect(screen.getByRole('dialog')).toHaveTextContent(
      'Aura si ferma per circa un minuto. Riavviarla adesso?',
    );
    expect(screen.getByRole('button', { name: 'Riavvia' })).toBeVisible();
  });
});
