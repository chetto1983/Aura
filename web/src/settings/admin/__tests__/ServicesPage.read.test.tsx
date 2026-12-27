import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import {
  KEYS,
  back,
  draw,
  json,
  question,
  radio,
  ready,
  serve,
  sidecar,
  technical,
} from './servicesHarness';

// What the Services page says of a thing it has not read, and what it counts as stored.

const value = (label: string) =>
  screen
    .getByText(label, { selector: '[data-slot=item-title]' })
    .closest('[data-slot=item]')
    ?.querySelector('[data-slot=item-value]')?.textContent;
const decisions = (url: string) => url === '/api/settings/decisions-models';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('ServicesPage, the documents row without the list', () => {
  it('keeps what a refused list still says of the local model', async () => {
    const server = serve();
    server.answer = (url) =>
      decisions(url) ? json({ error: 'OpenRouter is down', local_sidecar: false }, 502) : undefined;
    draw();
    await ready();
    await waitFor(() => {
      expect(value('Sorting documents')).toBe('Off');
    });
  });

  it.each([
    ['is still being read', () => new Promise<Response>(() => undefined), 'Checking…'],
    [
      'cannot be read at all',
      () => Promise.reject<Response>(new TypeError('Failed to fetch')),
      'Needs a look',
    ],
  ])('claims no route while the list %s', async (_name, answer, words) => {
    const server = serve();
    server.answer = (url) => (decisions(url) ? answer() : undefined);
    draw();
    await ready();
    await act(async () => {
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(value('Sorting documents')).toBe(words);
    });
    expect(value('Memory and search')).toBe("On Aura's computer");
  });
});

describe('ServicesPage, a service read once and then not', () => {
  it('does not keep the old word beside the failure', async () => {
    let asked = 0;
    const server = serve();
    server.answer = (url) => {
      if (url !== '/api/admin/sidecars') return undefined;
      asked += 1;
      // Starting is polled again in five seconds.
      return asked === 1
        ? json({ sidecars: [sidecar('stt', 'starting'), sidecar('tts', 'starting')] })
        : json({ error: 'down' }, 503);
    };
    draw();
    await ready();
    await waitFor(() => {
      expect(value('Listening')).toBe('Starting');
    });
    await waitFor(
      () => {
        expect(screen.getAllByText("Couldn't read whether it is running.")).toHaveLength(2);
      },
      { timeout: 8000 },
    );
    expect(value('Listening')).toBe('Needs a look');
  }, 15_000);
});

describe('ServicesPage, what is typed while the route is applied', () => {
  it('stays an edit: only what was sent is stored', async () => {
    const server = serve();
    let answer: (() => void) | undefined;
    server.answer = (url) =>
      url === '/api/settings/embedding-route'
        ? new Promise<Response>((resolve) => {
            answer = () => {
              resolve(new Response('{"restarting":false,"restart_required":true}'));
            };
          })
        : undefined;
    const { router } = draw();
    await ready();
    technical();
    const address = () => screen.getByLabelText('Embedding base URL');
    fireEvent.change(address(), { target: { value: 'http://sent:8081' } });
    fireEvent.click(screen.getByRole('button', { name: 'Preview change' }));
    const card = await screen.findByRole('region', { name: 'What this change does' });
    fireEvent.click(within(card).getByRole('checkbox'));
    fireEvent.click(within(card).getByRole('button', { name: 'Apply and restart' }));
    fireEvent.change(address(), { target: { value: 'http://typed-after:8081' } });
    // The daemon stored what was sent.
    server.answer = (url) =>
      url === '/api/settings'
        ? json({
            restart_required: true,
            restart_supported: true,
            settings: [
              {
                key: 'AURA_EMBED_BASE_URL',
                kind: 'string',
                secret: false,
                value: 'http://sent:8081',
                has_value: true,
                overridden: true,
                applied: 'boot',
              },
            ],
          })
        : undefined;
    await act(async () => {
      answer?.();
      await Promise.resolve();
    });
    expect(
      await screen.findByText('Saved. Restart Aura to switch to the new route.'),
    ).toBeVisible();
    expect(address()).toHaveValue('http://typed-after:8081');
    expect(screen.getByRole('button', { name: 'Preview change' })).toBeEnabled();
    await back(router);
    expect(question()).toBeInTheDocument();
  });
});

// Going back to Aura's own search deletes the stored rows: until the new process is up, a read
// answers the environment of the last boot, which still names the old route.
describe('ServicesPage, a read that still names the old route after "Apply"', () => {
  it('keeps the route that was sent as the stored one', async () => {
    const server = serve({ values: { [KEYS.model]: 'emb/one' } });
    server.answer = (url) =>
      url === '/api/settings' && server.posts.includes('/api/settings/embedding-route')
        ? json({
            restart_required: false,
            restart_supported: true,
            settings: [
              {
                key: KEYS.model,
                kind: 'string',
                secret: false,
                value: 'emb/one',
                has_value: true,
                overridden: false,
                applied: 'boot',
              },
            ],
          })
        : undefined;
    const { router } = draw();
    await ready();
    technical();
    fireEvent.click(radio('Local', 'Embedding backend route'));
    fireEvent.click(screen.getByRole('button', { name: 'Preview change' }));
    const card = await screen.findByRole('region', { name: 'What this change does' });
    fireEvent.click(within(card).getByRole('checkbox'));
    await act(async () => {
      fireEvent.click(within(card).getByRole('button', { name: 'Apply and restart' }));
      await Promise.resolve();
    });
    await screen.findByText('Saved. Restart Aura to switch to the new route.');

    expect(value('Memory and search')).toBe("On Aura's computer");
    expect(screen.queryByRole('button', { name: 'Preview change' })).toBeNull();
    await back(router);
    expect(question()).toBeNull();
  });
});
