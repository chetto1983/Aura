import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { expect, vi } from 'vitest';
import '../../../i18n/i18n';
import { ModelsPage } from '../ModelsPage';

/* oxlint-disable react/only-export-components -- a test harness, never hot-reloaded */
// The Models page over a stubbed daemon, and how a person works it.

export const STORED_KEY = 'sk-ant-stored-never-drawn';
export const TYPED_KEY = 'sk-ant-invented';
export const CLOUD_URL = 'https://openrouter.ai/api/v1';
export const LOCAL_URL = 'http://my-box:9999/v1';

export const KEYS = {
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

export function json(body: unknown, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }));
}

interface Options {
  readonly values?: Partial<Record<string, string>>;
  readonly claudeKeyStored?: boolean;
  readonly restartKeys?: readonly string[];
  readonly restartRequired?: boolean;
  readonly connected?: boolean;
}

export function serve({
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
  let waiting = restartRequired;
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
      if (url === '/api/admin/restart') {
        waiting = false;
        return json({}, 202);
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
        restart_required: waiting,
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

export function draw() {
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

export const combo = (name: string) => screen.getByRole('combobox', { name });
export const query = (name: string) => screen.queryByRole('combobox', { name });
export const ready = () => screen.findByRole('combobox', { name: 'Model' });
export const saveButton = () => screen.getByRole('button', { name: 'Save' });
export const details = (summary: string) => {
  const found = screen
    .getAllByText(summary, { selector: '[data-slot=item-title]' })
    .find((title) => title.closest('summary') !== null)
    ?.closest('details');
  if (!found) throw new Error(`no ${summary}`);
  return found;
};
export const technical = () => details('Technical details');
/** Opens "Service" and chooses. */
export const choose = (name: string) => {
  details('Service').setAttribute('open', '');
  fireEvent.click(screen.getByRole('radio', { name }));
};
export const pick = async (name: string, option: RegExp) => {
  await waitFor(() => {
    expect(combo(name)).toBeEnabled();
  });
  fireEvent.click(combo(name));
  fireEvent.click(await screen.findByRole('option', { name: option }));
};
export const changeKey = (value: string) => {
  fireEvent.click(screen.getByRole('button', { name: 'Change: Key' }));
  fireEvent.change(screen.getByLabelText('Key', { exact: true }), { target: { value } });
};
export const back = (router: ReturnType<typeof draw>['router']) => act(() => router.navigate(-1));
export const question = () => screen.queryByRole('dialog', { name: 'You have unsaved changes' });
/** What a person reads and hears outside the technical card. */
export const plainText = (container: HTMLElement) => {
  const copy = container.cloneNode(true) as HTMLElement;
  for (const card of copy.querySelectorAll('details')) {
    if (card.textContent.includes('AURA_')) card.remove();
  }
  return copy.textContent;
};
export const BANNED = /AURA_|ANTHROPIC|token|sidecar|embedding|routing|instradamento|endpoint/i;
