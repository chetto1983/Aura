import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import i18n from '../../../i18n/i18n';
import { chooseOption } from '../../../test/chooseOption';
import { ModelsPage } from '../ModelsPage';

const STORED_KEY = 'sk-ant-stored-never-drawn';
const TYPED_KEY = 'sk-ant-invented';
const CLOUD_URL = 'https://openrouter.ai/api/v1';
const LOCAL_URL = 'http://my-box:9999/v1';

const KEYS = {
  provider: 'AURA_LLM_PROVIDER',
  url: 'AURA_LLM_BASE_URL',
  model: 'AURA_LLM_MODEL',
  sort: 'AURA_OPENROUTER_PROVIDER_SORT',
  claude: 'ANTHROPIC_API_KEY',
  image: 'AURA_IMAGE_MODEL',
  video: 'AURA_VIDEO_MODEL',
  stt: 'AURA_STT_CLOUD_MODEL',
  tts: 'AURA_TTS_MODEL',
  voice: 'AURA_TTS_CLOUD_VOICE',
} as const;

const CATALOGUES: Record<string, unknown> = {
  image: { models: [{ kind: 'image', id: 'img/one', has_price: false }] },
  video: { models: [{ kind: 'video', id: 'vid/one', has_price: false }] },
  transcription: { models: [{ kind: 'transcription', id: 'stt/one', has_price: false }] },
  speech: {
    models: [{ kind: 'speech', id: 'tts/one', has_price: false, voices: ['alba', 'bruno'] }],
  },
};

const LLM_MODELS: Record<string, readonly string[]> = {
  openrouter: ['cloud/model', 'cloud/other'],
  llamacpp: ['local-model'],
  anthropic: ['claude-model'],
  chatgpt: ['account-model'],
};

function json(body: unknown, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }));
}

interface Options {
  readonly values?: Partial<Record<string, string>>;
  readonly claudeKeyStored?: boolean;
  readonly restartKeys?: readonly string[];
  readonly restartRequired?: boolean;
  readonly connected?: boolean;
}

function serve({
  values = {},
  claudeKeyStored = false,
  restartKeys,
  restartRequired = false,
  connected = true,
}: Options = {}) {
  const rows = new Map<string, string | undefined>(
    Object.entries({
      [KEYS.provider]: 'openrouter',
      [KEYS.url]: CLOUD_URL,
      [KEYS.model]: 'cloud/model',
      [KEYS.sort]: '',
      [KEYS.image]: '',
      [KEYS.video]: 'vid/one',
      [KEYS.stt]: '',
      [KEYS.tts]: '',
      [KEYS.voice]: '',
      ...values,
    }),
  );
  let stored = claudeKeyStored;
  let signedIn = connected;
  const server = {
    puts: [] as [string, unknown][],
    catalogueAsks: [] as string[],
    /** What answers instead of the usual, to any request. */
    answer: (_url: string, _method: string): Promise<Response> | undefined => undefined,
  };
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : String(input);
      const method = init?.method ?? 'GET';
      if (method === 'PUT') server.puts.push([url, JSON.parse(init?.body as string)]);
      if (url.startsWith('/api/settings/llm-models')) server.catalogueAsks.push(url);
      const other = server.answer(url, method);
      if (other !== undefined) return other;
      if (method === 'PUT') {
        const body = JSON.parse(init?.body as string) as {
          value?: string;
          settings?: Record<string, string>;
        };
        const written = body.settings ?? { [url.split('/').pop() ?? '']: body.value ?? '' };
        for (const [key, value] of Object.entries(written)) {
          if (key === KEYS.claude) stored = true;
          else rows.set(key, value);
        }
        return json({});
      }
      if (url === '/api/settings/chatgpt') {
        signedIn = false;
        return json({ disconnected: true });
      }
      if (url === '/api/settings/chatgpt/status') {
        return json({
          connected: signedIn,
          plan_enabled: signedIn,
          email: 'operator@example.com',
          status: signedIn ? 'approved' : 'disconnected',
        });
      }
      if (url === '/api/settings/llm-routes') {
        return json({
          routes: [{ provider: 'llamacpp', base_url: LOCAL_URL, model: 'local-model' }],
        });
      }
      if (url.startsWith('/api/settings/llm-models')) {
        const provider = new URL(url, 'http://x').searchParams.get('provider') ?? '';
        return json({
          models: (LLM_MODELS[provider] ?? []).map((id) => ({ id, has_price: false })),
        });
      }
      const media = /^\/api\/settings\/(\w+)-models/.exec(url)?.[1];
      if (media !== undefined) return json(CATALOGUES[media] ?? { models: [] });
      return json({
        restart_required: restartRequired,
        restart_keys: restartKeys,
        restart_supported: true,
        settings: [...rows, [KEYS.claude, stored ? STORED_KEY : ''] as const].map(
          ([key, value = '']) => ({
            key,
            label: key,
            kind: 'string',
            secret: key === KEYS.claude,
            value,
            has_value: value !== '',
            overridden: value !== '',
            applied: 'live',
          }),
        ),
      });
    }),
  );
  return server;
}

function draw() {
  const router = createMemoryRouter([{ path: '*', element: <ModelsPage /> }], {
    initialEntries: [
      { pathname: '/', state: { surface: 'chat' } },
      { pathname: '/', state: { surface: 'settings', settings: 'model' } },
    ],
    initialIndex: 1,
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { ...view, router };
}

const combo = (name: string) => screen.getByRole('combobox', { name });
const query = (name: string) => screen.queryByRole('combobox', { name });
const ready = () => screen.findByRole('combobox', { name: 'Model' });
const saveButton = () => screen.getByRole('button', { name: 'Save' });
const details = (summary: string) => {
  const found = screen
    .getAllByText(summary, { selector: '[data-slot=item-title]' })
    .find((title) => title.closest('summary') !== null)
    ?.closest('details');
  if (!found) throw new Error(`no ${summary}`);
  return found;
};
const technical = () => details('Technical details');
/** Opens "Service" and chooses. */
const choose = (name: string) => {
  details('Service').setAttribute('open', '');
  fireEvent.click(screen.getByRole('radio', { name }));
};
const pick = async (name: string, option: RegExp) => {
  await waitFor(() => {
    expect(combo(name)).toBeEnabled();
  });
  fireEvent.click(combo(name));
  fireEvent.click(await screen.findByRole('option', { name: option }));
};
const changeKey = (value: string) => {
  fireEvent.click(screen.getByRole('button', { name: 'Change: Key' }));
  fireEvent.change(screen.getByLabelText('Key', { exact: true }), { target: { value } });
};
const back = (router: ReturnType<typeof draw>['router']) => act(() => router.navigate(-1));
const question = () => screen.queryByRole('dialog', { name: 'You have unsaved changes' });
/** What a person reads and hears outside the technical card. */
const plainText = (container: HTMLElement) => {
  const copy = container.cloneNode(true) as HTMLElement;
  for (const card of copy.querySelectorAll('details')) {
    if (card.textContent?.includes('AURA_')) card.remove();
  }
  return copy.textContent ?? '';
};
const BANNED = /AURA_|ANTHROPIC|token|sidecar|embedding|routing|instradamento|endpoint/i;

afterEach(async () => {
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

describe('ModelsPage', () => {
  it('shows the service as one choice among five, and the conversation’s rows', async () => {
    serve();
    draw();
    await ready();
    expect(within(details('Service')).getAllByRole('radio', { hidden: true })).toHaveLength(5);
    expect(details('Service')).toHaveTextContent(/Service\s*Cloud/);
    expect(screen.getByRole('heading', { name: 'Conversation' })).toBeVisible();
    expect(screen.getByLabelText('Address')).toHaveValue(CLOUD_URL);
    // The key belongs to Claude.
    expect(screen.queryByRole('button', { name: 'Change: Key' })).toBeNull();
  });

  it('shows the images, video and voice rows, the timbre only with an online voice', async () => {
    serve();
    draw();
    await ready();
    expect(screen.getByRole('heading', { name: 'Images, video and voice' })).toBeVisible();
    for (const name of ['Images', 'Video', 'Listening', 'Voice']) expect(combo(name)).toBeVisible();
    expect(query('Tone of voice')).toBeNull();
    expect(combo('Listening')).toHaveTextContent('On Aura’s computer');
    expect(combo('Voice')).toHaveTextContent('On Aura’s computer');
    expect(screen.queryByText('Online')).toBeNull();

    await pick('Voice', /tts\/one/);
    expect(combo('Tone of voice')).toHaveTextContent('alba');
    expect(screen.getByText('Online')).toBeVisible();

    await pick('Voice', /On Aura’s computer/);
    expect(query('Tone of voice')).toBeNull();
    expect(saveButton()).toBeDisabled();
  });

  it('offers this computer for listening and voice only', async () => {
    serve();
    draw();
    await ready();
    fireEvent.click(combo('Images'));
    await screen.findByRole('option', { name: /img\/one/ });
    expect(screen.queryByRole('option', { name: /On Aura’s computer/ })).toBeNull();
  });

  it('keeps OpenRouter’s order and the names in the closed card', async () => {
    serve();
    draw();
    await ready();
    expect(technical().open).toBe(false);
    expect(technical()).toContainElement(screen.getByLabelText('OpenRouter: sort providers by'));
    for (const key of Object.values(KEYS)) {
      expect(technical()).toHaveTextContent(`${key} · `);
    }
  });

  it('uses no technician’s word outside the card, in either language', async () => {
    for (const language of ['en', 'it']) {
      await i18n.changeLanguage(language);
      serve({ values: { [KEYS.tts]: 'tts/one', [KEYS.voice]: 'alba' } });
      const { container, unmount } = draw();
      await screen.findByRole('combobox', { name: language === 'en' ? 'Model' : 'Modello' });
      await waitFor(() => {
        expect(plainText(container)).not.toMatch(/Reading|Sto leggendo/);
      });
      expect(plainText(container)).not.toMatch(BANNED);
      unmount();
      vi.unstubAllGlobals();
    }
  });

  it('gives each service its own model and address back, and counts nothing edited', async () => {
    serve();
    draw();
    await ready();
    choose('Local');
    expect(screen.getByLabelText('Address')).toHaveValue(LOCAL_URL);
    expect(combo('Model')).toHaveTextContent('local-model');
    expect(saveButton()).toBeEnabled();
    choose('Cloud');
    expect(screen.getByLabelText('Address')).toHaveValue(CLOUD_URL);
    expect(combo('Model')).toHaveTextContent('cloud/model');
    expect(saveButton()).toBeDisabled();
  });

  it('counts nothing edited on the way back to a service routed by the environment', async () => {
    serve({ values: { [KEYS.provider]: '' } });
    draw();
    await ready();
    choose('Local');
    choose('Cloud');
    expect(saveButton()).toBeDisabled();
  });

  it('hides the address where it cannot be edited', async () => {
    serve();
    draw();
    await ready();
    for (const service of ['Claude', 'ChatGPT']) {
      choose(service);
      expect(screen.queryByLabelText('Address')).toBeNull();
    }
    choose('Ollama');
    expect(screen.getByLabelText('Address')).toBeVisible();
  });

  it('saves a first Claude key alone, says what is next, then the route', async () => {
    const server = serve();
    const { container } = draw();
    await ready();
    choose('Claude');
    changeKey(TYPED_KEY);
    fireEvent.click(saveButton());
    expect(await screen.findByText(/Pick a model from the account's list/)).toBeVisible();
    expect(server.puts).toEqual([[`/api/settings/${KEYS.claude}`, { value: TYPED_KEY }]]);
    expect(container.innerHTML).not.toContain(TYPED_KEY);
    expect(container.innerHTML).not.toContain(STORED_KEY);

    await pick('Model', /claude-model/);
    server.puts.length = 0;
    fireEvent.click(saveButton());
    expect(await screen.findByText('Saved.')).toBeVisible();
    expect(server.puts).toEqual([
      [
        '/api/settings/llm-profile',
        {
          settings: {
            [KEYS.model]: 'claude-model',
            [KEYS.url]: 'https://api.anthropic.com',
            [KEYS.provider]: 'anthropic',
          },
        },
      ],
    ]);
  });

  it('writes nothing of a held route, and the rest of the batch last', async () => {
    const server = serve({ connected: false });
    draw();
    await ready();
    choose('ChatGPT');
    // Only the route is edited and it cannot be saved: nothing to press.
    expect(saveButton()).toBeDisabled();
    technical().setAttribute('open', '');
    await chooseOption('OpenRouter: sort providers by', 'Price');
    await pick('Images', /img\/one/);
    await pick('Voice', /tts\/one/);
    fireEvent.click(saveButton());
    expect(await screen.findByText(/except the choice of the model/)).toBeVisible();
    expect(server.puts.map(([url]) => url)).toEqual([
      `/api/settings/${KEYS.image}`,
      `/api/settings/${KEYS.tts}`,
      `/api/settings/${KEYS.voice}`,
      '/api/settings/llm-profile',
    ]);
    expect(server.puts.at(-1)?.[1]).toEqual({ settings: { [KEYS.sort]: 'price' } });
    expect(saveButton()).toBeDisabled();
  });

  it('keeps every edit when the server refuses the key', async () => {
    const server = serve();
    server.answer = (url) =>
      url.endsWith(KEYS.claude) ? json({ error: 'refused' }, 400) : undefined;
    const { container } = draw();
    await ready();
    choose('Claude');
    changeKey(TYPED_KEY);
    await pick('Voice', /tts\/one/);
    fireEvent.click(saveButton());
    expect(await screen.findByRole('alert')).toHaveTextContent('refused');
    expect(screen.getByRole('alert')).not.toHaveTextContent(TYPED_KEY);
    expect(screen.getByLabelText('Key', { exact: true })).toHaveValue(TYPED_KEY);
    expect(combo('Voice')).toHaveTextContent('tts/one');
    expect(details('Service')).toHaveTextContent(/Service\s*Claude/);
    expect(server.puts).toHaveLength(1);
    expect(container.innerHTML).not.toContain(STORED_KEY);
  });

  it('asks for the account’s list again after a replaced key, held or not', async () => {
    const server = serve({ claudeKeyStored: true });
    server.answer = (url) =>
      url.startsWith('/api/settings/llm-models') && url.includes('anthropic')
        ? json({ error: 'key refused' }, 502)
        : undefined;
    draw();
    await ready();
    choose('Claude');
    expect(await screen.findByText(/key refused/)).toBeVisible();
    changeKey(TYPED_KEY);
    server.answer = () => undefined;
    const before = server.catalogueAsks.length;
    fireEvent.click(saveButton());
    await waitFor(() => {
      expect(server.catalogueAsks.length).toBeGreaterThan(before);
    });
    expect(server.puts.map(([url]) => url)).toEqual([`/api/settings/${KEYS.claude}`]);
  });

  it('blocks the route when the ChatGPT account is signed out on the open page', async () => {
    serve();
    draw();
    await ready();
    choose('ChatGPT');
    await pick('Model', /account-model/);
    expect(saveButton()).toBeEnabled();
    fireEvent.click(screen.getByRole('button', { name: 'Disconnect ChatGPT' }));
    await waitFor(() => {
      expect(combo('Model')).toBeDisabled();
    });
    expect(saveButton()).toBeDisabled();
  });

  it.each([
    ['fails', () => json({ error: 'down' }, 502)],
    ['never answers', () => new Promise<Response>(() => undefined)],
  ])('keeps the present model when the list %s', async (_name, answer) => {
    const server = serve();
    server.answer = (url) => (url.includes('-models') ? answer() : undefined);
    draw();
    await ready();
    await new Promise((resolve) => setTimeout(resolve, 700));
    expect(combo('Model')).toHaveTextContent('cloud/model');
    expect(combo('Video')).toHaveTextContent('vid/one');
    expect(saveButton()).toBeDisabled();
  });

  it.each([
    ['one of this page’s', [KEYS.tts], true],
    ['another page’s', ['AURA_EMBED_MODEL'], false],
    ['not named', undefined, true],
  ])('says a change waits for a restart when the key is %s', async (_name, restartKeys, shown) => {
    serve({ restartRequired: true, ...(restartKeys === undefined ? {} : { restartKeys }) });
    const { container } = draw();
    await ready();
    expect(screen.queryByText('A change is waiting for Aura to restart.') !== null).toBe(shown);
    expect(screen.queryByRole('button', { name: 'Restart Aura' }) !== null).toBe(shown);
    expect(plainText(container)).not.toMatch(BANNED);
  });

  it('asks before an edit is left, and not after it is saved', async () => {
    serve();
    const { router } = draw();
    await ready();
    choose('Local');
    await back(router);
    expect(question()).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Stay' }));
    fireEvent.click(saveButton());
    await screen.findByText('Saved.');
    await back(router);
    expect(question()).toBeNull();
    expect(router.state.location.state).toEqual({ surface: 'chat' });
  });

  it('speaks Italian with the plain words', async () => {
    await i18n.changeLanguage('it');
    serve({
      claudeKeyStored: true,
      values: { [KEYS.provider]: 'anthropic', [KEYS.tts]: 'tts/one' },
    });
    draw();
    await screen.findByRole('combobox', { name: 'Modello' });
    for (const name of ['Immagini', 'Video', 'Ascolto', 'Voce', 'Timbro']) {
      expect(combo(name)).toBeVisible();
    }
    expect(screen.getByRole('heading', { name: 'Conversazione' })).toBeVisible();
    expect(screen.getByRole('heading', { name: 'Immagini, video e voce' })).toBeVisible();
    expect(details('Servizio')).toHaveTextContent(/Servizio\s*Claude/);
    expect(screen.getByRole('button', { name: 'Cambia: Chiave' })).toBeVisible();
    expect(combo('Ascolto')).toHaveTextContent('Sul computer di Aura');
    expect(screen.getByText('In rete')).toBeVisible();
  });
});
