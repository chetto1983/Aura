/* oxlint-disable react/only-export-components -- a test harness, never hot-reloaded */
// The Services page over a stubbed daemon.
import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { vi } from 'vitest';
import '../../../i18n/i18n';
import { ServicesPage } from '../ServicesPage';

export const STORED_KEY = 'emb-stored-never-drawn';
export const TYPED_KEY = 'emb-typed-invented';
export const LOCAL_BASE = 'http://aura-llama-embed:8081';

export const KEYS = {
  localURL: 'AURA_EMBED_BASE_URL',
  cloudURL: 'AURA_EMBED_CLOUD_BASE_URL',
  model: 'AURA_EMBED_MODEL',
  apiKey: 'AURA_EMBED_CLOUD_API_KEY',
  decide: 'AURA_DECIDE_MODEL',
  stt: 'AURA_STT_CLOUD_MODEL',
  tts: 'AURA_TTS_MODEL',
} as const;

export const PREVIEW = {
  space: 'es1-new',
  space_label: 'other',
  memory_space: 'es1-new',
  native_width: 768,
  dimensions: 768,
  width_warning: false,
  chars_per_second: 400,
  input_limit: 2048,
  work: { types: [], passages_over_limit: 0 },
  tokens: 100,
  cost_usd: 0,
  local: true,
  duration_seconds: 1,
  floors_calibrated: true,
  refusals: [],
};

export function json(body: unknown, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }));
}

export const sidecar = (
  backend: 'stt' | 'tts',
  state: string,
  wanted = true,
  health = 'healthy',
) => ({ name: `aura-${backend}`, backend, wanted, state, health });

interface Options {
  readonly values?: Partial<Record<string, string>>;
  readonly sidecars?: readonly unknown[];
  readonly restartRequired?: boolean;
  readonly restartKeys?: readonly string[];
  readonly restartSupported?: boolean;
  readonly keyStored?: boolean;
  readonly localDecider?: boolean;
  readonly applied?: { readonly restarting: boolean; readonly restart_required: boolean };
}

export function serve({
  values = {},
  sidecars = [sidecar('stt', 'running'), sidecar('tts', 'running')],
  restartRequired = false,
  restartKeys,
  restartSupported = true,
  keyStored = false,
  localDecider = true,
  applied = { restarting: false, restart_required: true },
}: Options = {}) {
  const rows = new Map<string, string | undefined>(
    Object.entries({
      [KEYS.localURL]: LOCAL_BASE,
      [KEYS.cloudURL]: '',
      [KEYS.model]: '',
      [KEYS.decide]: '',
      [KEYS.stt]: '',
      [KEYS.tts]: '',
      ...values,
    }),
  );
  let stored = keyStored;
  let waiting = restartRequired;
  const server = {
    puts: [] as [string, unknown][],
    posts: [] as string[],
    /** What answers instead of the usual, to any request. */
    answer: (_url: string, _method: string): Promise<Response> | undefined => undefined,
  };
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : String(input);
      const method = init?.method ?? 'GET';
      if (method === 'PUT') server.puts.push([url, JSON.parse(init?.body as string)]);
      if (method === 'POST') server.posts.push(url);
      const other = server.answer(url, method);
      if (other !== undefined) return other;
      if (url === '/api/settings/embedding-route/preview') return json(PREVIEW);
      if (url === '/api/settings/embedding-route') {
        const route = JSON.parse(init?.body as string) as Record<string, string>;
        for (const [key, value] of Object.entries(route)) {
          if (key !== 'confirm_space') rows.set(key, value);
        }
        waiting = applied.restart_required;
        return json({ space: 'es1-new', ...applied });
      }
      if (method === 'PUT') {
        const body = JSON.parse(init?.body as string) as { value?: string };
        const key = url.split('/').pop() ?? '';
        if (key === KEYS.apiKey) stored = true;
        else rows.set(key, body.value ?? '');
        return json({});
      }
      if (url === '/api/admin/sidecars') return json({ sidecars });
      if (url === '/api/admin/restart') {
        waiting = false;
        return json({}, 202);
      }
      if (url === '/api/settings/embedding-space') {
        return json({ space: 'es1', space_label: 'local', floors_calibrated: true, tenants: [] });
      }
      if (url === '/api/settings/llm-routes') return json({ routes: [] });
      if (url === '/api/settings/decisions-models') {
        return json({
          models: [{ kind: 'decisions', id: 'liquid/d1', has_price: false }],
          local_sidecar: localDecider,
        });
      }
      if (url.endsWith('-models')) {
        return json({ models: [{ kind: 'embeddings', id: 'emb/one', has_price: false }] });
      }
      return json({
        restart_required: waiting,
        restart_keys: restartKeys,
        restart_supported: restartSupported,
        settings: [...rows, [KEYS.apiKey, stored ? STORED_KEY : ''] as const].map(
          ([key, value = '']) => ({
            key,
            label: key,
            kind: 'string',
            secret: key === KEYS.apiKey,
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
  const router = createMemoryRouter([{ path: '*', element: <ServicesPage /> }], {
    initialEntries: [
      { pathname: '/', state: { surface: 'chat' } },
      { pathname: '/', state: { surface: 'settings', settings: 'backends' } },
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

export const ready = () => screen.findByText('Memory and search');
export const technical = () => {
  const details = screen.getByText('Technical details').closest('details');
  if (details === null) throw new Error('no technical card');
  details.setAttribute('open', '');
  return details;
};
export const radio = (group: string, name: string) => {
  const found = screen.getByRole('radiogroup', { name, hidden: true });
  const option = [...found.querySelectorAll('label')].find((label) => label.textContent === group);
  const input = option?.querySelector('input');
  if (!input) throw new Error(`no ${group} in ${name}`);
  return input;
};
export const saveButton = () => screen.getByRole('button', { name: 'Save' });
export const restartButton = () => screen.queryAllByRole('button', { name: 'Restart Aura' });
export const back = (router: ReturnType<typeof draw>['router']) => act(() => router.navigate(-1));
export const question = () => screen.queryByRole('dialog', { name: 'You have unsaved changes' });
export const stay = () => {
  fireEvent.click(screen.getByRole('button', { name: 'Stay' }));
};
