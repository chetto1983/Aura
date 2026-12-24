import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import i18n from '../../../i18n/i18n';
import { SpendingPage } from '../SpendingPage';

const STORED_SECRET = 'sk-or-v1-stored-never-drawn';

const KEYS = {
  cap: 'AURA_OPENROUTER_SERVICES_CAP_USD',
  management: 'AURA_OPENROUTER_MANAGEMENT_KEY',
  maxTokens: 'AURA_LLM_MAX_TOKENS',
  steps: 'AURA_LOOP_MAX_STEPS',
  wallclock: 'AURA_LOOP_MAX_WALLCLOCK_SEC',
  after: 'AURA_LOOP_BACKGROUND_AFTER_SEC',
} as const;

function row(key: string, value: string, extra: Record<string, unknown> = {}) {
  return {
    key,
    label: key,
    kind: 'int',
    secret: false,
    value,
    has_value: value !== '',
    overridden: false,
    applied: 'live',
    ...extra,
  };
}

interface Server {
  /** Each write, in order. */
  readonly puts: [string, unknown][];
  readonly deletes: string[];
  readonly rows: Map<string, ReturnType<typeof row>>;
  /** What answers instead of the usual, to any request. */
  answer: (url: string) => Promise<Response> | undefined;
}

function json(body: unknown, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }));
}

function overview() {
  const kpi = (metric: string, value: number) => ({
    metric,
    value,
    delta_percent: 20,
    series: [1, 2, 3],
  });
  return {
    kpis: [
      kpi('total_usage', 5.52),
      kpi('request_count', 3000),
      kpi('tokens_total', 52_100_000),
      kpi('cache_hit_rate', 0.515),
      kpi('blended_cost_per_million_tokens', 0.11),
    ],
    top_identities: [
      { identity_id: 'a', name: 'alice@example.com', masked_label: 'sk-or…61c', lifetime_spend: 9 },
    ],
    over_allocation: { triggered: true, sum_caps: 25, available: 20, uncapped_keys: 0 },
  };
}

function serve(spend: () => Promise<Response> = () => json(overview())): Server {
  const server: Server = {
    puts: [],
    deletes: [],
    rows: new Map(
      [
        row(KEYS.cap, '10', { kind: 'string', overridden: true }),
        row(KEYS.management, STORED_SECRET, {
          kind: 'string',
          secret: true,
          has_value: true,
          overridden: true,
        }),
        row(KEYS.maxTokens, '4096'),
        row(KEYS.steps, '25'),
        row(KEYS.wallclock, '300'),
        row(KEYS.after, '60'),
      ].map((item) => [item.key, item]),
    ),
    answer: () => undefined,
  };
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : String(input);
      const method = init?.method ?? 'GET';
      if (url.includes('/api/admin/spend/overview')) return spend();
      if (url.includes('/api/admin/identities')) return json({ identities: [] });
      if (url.endsWith('/llm-routes')) return json({ routes: [] });
      if (method === 'PUT') {
        const body = JSON.parse(init?.body as string) as {
          value?: string;
          settings?: Record<string, string>;
        };
        server.puts.push([url, body]);
        const other = server.answer(url);
        if (other !== undefined) return other;
        const written = body.settings ?? { [url.split('/').pop() ?? '']: body.value ?? '' };
        for (const [key, value] of Object.entries(written)) {
          const old = server.rows.get(key);
          if (old === undefined || old.secret) continue;
          server.rows.set(key, { ...old, value, overridden: true });
        }
        return json({});
      }
      const other = server.answer(url);
      if (other !== undefined) return other;
      if (method === 'DELETE') {
        const key = url.split('/').pop() ?? '';
        server.deletes.push(key);
        const old = server.rows.get(key);
        if (old !== undefined) server.rows.set(key, { ...old, value: '', overridden: false });
        return json({ key, deleted: true, restart_required: false });
      }
      return json({ restart_required: false, settings: [...server.rows.values()] });
    }),
  );
  return server;
}

function draw() {
  const router = createMemoryRouter([{ path: '*', element: <SpendingPage /> }], {
    initialEntries: [
      { pathname: '/', state: { surface: 'chat' } },
      { pathname: '/', state: { surface: 'settings', settings: 'budget' } },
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

const field = (name: string) => screen.getByLabelText(name, { exact: true });
const change = (name: string, value: string) => {
  fireEvent.change(field(name), { target: { value } });
};
const saveButton = () => screen.getByRole('button', { name: 'Save' });
const card = () => {
  const details = screen.getByText('Technical details').closest('details');
  if (details === null) throw new Error('no technical card');
  return details;
};
const ready = () => screen.findByLabelText('Monthly limit for services');
const typeKey = (value: string) => {
  fireEvent.click(screen.getByRole('button', { name: 'Change: OpenRouter management key' }));
  change('OpenRouter management key', value);
};
const back = (router: ReturnType<typeof draw>['router']) => act(() => router.navigate(-1));
const question = () => screen.queryByRole('dialog', { name: 'You have unsaved changes' });

afterEach(async () => {
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

describe('SpendingPage', () => {
  it('shows the twelve days’ total and who spent most; the rest is in the closed card', async () => {
    serve();
    draw();
    await ready();
    expect(await screen.findByText('Last 12 days')).toBeVisible();
    expect(screen.getByText('$5.52')).toBeVisible();
    expect(screen.getByText('Who has spent most, all time')).toBeVisible();
    expect(screen.getByText('alice@example.com')).toBeVisible();
    expect(screen.getByText('$9.00')).toBeVisible();
    expect(screen.getByText(/Assigned caps total more than/)).toBeVisible();
    expect(card().open).toBe(false);
    for (const figure of ['3K', '52.1M', '51.5%', '$0.11']) {
      expect(card()).toContainElement(screen.getByText(figure));
    }
    expect(card().querySelectorAll('polyline')).toHaveLength(4);
  });

  it('keeps steps and time in view, the other six limits in the card', async () => {
    serve();
    draw();
    await ready();
    expect(field('Steps at most')).toBeVisible();
    expect(field('Steps at most')).toHaveValue(25);
    expect(field('Time at most')).toBeVisible();
    for (const name of [
      'Max response tokens',
      'Context window tokens',
      'Reserved output tokens',
      'Compact history at % of window',
      'Background a tool call after (seconds)',
      'Max seconds for a background tool call',
    ]) {
      expect(card()).toContainElement(field(name));
      expect(field(name)).not.toBeVisible();
    }
    // No variable name outside the card.
    for (const found of screen.getAllByText(/AURA_/)) expect(card()).toContainElement(found);
  });

  it('writes the batch first, then the cap, the key and the background limit', async () => {
    const server = serve();
    draw();
    await ready();
    change('Monthly limit for services', '12');
    typeKey('sk-or-v1-typed');
    change('Steps at most', '30');
    change('Time at most', '600');
    change('Background a tool call after (seconds)', '90');
    fireEvent.click(saveButton());
    expect(await screen.findByText('Saved.')).toBeVisible();
    expect(server.puts).toEqual([
      ['/api/settings/llm-profile', { settings: { [KEYS.steps]: '30', [KEYS.wallclock]: '600' } }],
      [`/api/settings/${KEYS.cap}`, { value: '12' }],
      [`/api/settings/${KEYS.management}`, { value: 'sk-or-v1-typed' }],
      [`/api/settings/${KEYS.after}`, { value: '90' }],
    ]);
    // The key's field is gone with what was typed in it.
    expect(screen.queryByLabelText('OpenRouter management key', { exact: true })).toBeNull();
    expect(screen.getByRole('button', { name: 'Change: OpenRouter management key' })).toBeVisible();
    expect(saveButton()).toBeDisabled();
  });

  it('a refused batch stops the rest, keeps every edit and opens the card', async () => {
    const server = serve();
    server.answer = (url) =>
      url.endsWith('llm-profile') ? json({ error: 'must be an int' }, 400) : undefined;
    draw();
    await ready();
    change('Monthly limit for services', '12');
    change('Max response tokens', '1');
    expect(card().open).toBe(false);
    fireEvent.click(saveButton());
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Not everything is confirmed as saved: must be an int. Your changes are still here, and saving again is safe.',
    );
    expect(server.puts).toHaveLength(1);
    expect(card().open).toBe(true);
    expect(field('Max response tokens')).toHaveValue(1);
    expect(field('Monthly limit for services')).toHaveValue('12');
  });

  it('leaves the card closed when the refused save had nothing of its own', async () => {
    const server = serve();
    server.answer = (url) => (url.includes('llm-profile') ? json({ error: 'no' }, 400) : undefined);
    draw();
    await ready();
    change('Steps at most', '30');
    fireEvent.click(saveButton());
    await screen.findByRole('alert');
    expect(card().open).toBe(false);
  });

  it('survives a refused second write and a network gone, and saves again', async () => {
    const server = serve();
    server.answer = (url) => (url.endsWith(KEYS.cap) ? json({ error: 'refused' }, 400) : undefined);
    const { container } = draw();
    await ready();
    change('Steps at most', '30');
    change('Monthly limit for services', '12');
    typeKey('sk-or-v1-typed');
    fireEvent.click(saveButton());
    expect(await screen.findByRole('alert')).toHaveTextContent('refused');

    server.answer = () => Promise.reject(new TypeError('Failed to fetch'));
    fireEvent.click(saveButton());
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent('Failed to fetch');
    });
    expect(field('Steps at most')).toHaveValue(30);
    expect(field('Monthly limit for services')).toHaveValue('12');
    expect(field('OpenRouter management key')).toHaveValue('sk-or-v1-typed');
    expect(container.innerHTML).not.toContain(STORED_SECRET);
    expect(screen.getByRole('alert')).not.toHaveTextContent('sk-or');

    server.answer = () => undefined;
    server.puts.length = 0;
    fireEvent.click(saveButton());
    expect(await screen.findByText('Saved.')).toBeVisible();
    // The batch had landed, so only what had not is sent again.
    expect(server.puts.map(([url]) => url)).toEqual([
      `/api/settings/${KEYS.cap}`,
      `/api/settings/${KEYS.management}`,
    ]);
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('keeps what is typed while a save is on its way', async () => {
    const server = serve();
    let answer: ((response: Response) => void) | undefined;
    server.answer = (url) =>
      url.endsWith(KEYS.cap)
        ? new Promise<Response>((resolve) => {
            answer = resolve;
          })
        : undefined;
    const { router } = draw();
    await ready();
    change('Monthly limit for services', '12');
    fireEvent.click(saveButton());
    change('Steps at most', '40');
    await back(router);
    expect(await screen.findByRole('dialog', { name: 'Saving your changes' })).toHaveTextContent(
      'What you typed after pressing Save is not part of it',
    );
    fireEvent.click(screen.getByRole('button', { name: 'Stay' }));
    server.answer = () => undefined;
    await act(async () => {
      answer?.(new Response('{}', { status: 200 }));
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(saveButton()).toBeEnabled();
    });
    expect(field('Steps at most')).toHaveValue(40);
    expect(screen.queryByText('Saved.')).toBeNull();
  });

  it('reads the spend again after a save, which a new key changes', async () => {
    const server: Server = serve(() =>
      server.puts.some(([url]) => url.endsWith(KEYS.management))
        ? json(overview())
        : json({ error: 'no key' }, 503),
    );
    draw();
    await ready();
    const unread = "Couldn't load the spend. Try refreshing.";
    expect(await screen.findByText(unread)).toBeVisible();
    typeKey('sk-or-v1-typed');
    fireEvent.click(saveButton());
    await waitFor(() => {
      expect(screen.queryByText(unread)).toBeNull();
    });
  });

  it('asks before an edit is left, and not after it is saved', async () => {
    serve();
    const { router } = draw();
    await ready();
    change('Steps at most', '30');
    await back(router);
    expect(question()).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Stay' }));
    fireEvent.click(saveButton());
    await screen.findByText('Saved.');
    await back(router);
    expect(question()).toBeNull();
    expect(router.state.location.state).toEqual({ surface: 'chat' });
  });

  it('never draws the stored key, and opens an empty field to change it', async () => {
    const server = serve();
    const { container } = draw();
    await ready();
    expect(screen.getByText('Saved')).toBeVisible();
    expect(screen.queryByLabelText('OpenRouter management key', { exact: true })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Change: OpenRouter management key' }));
    expect(field('OpenRouter management key')).toHaveValue('');
    expect(field('OpenRouter management key')).toHaveFocus();
    expect(container.innerHTML).not.toContain(STORED_SECRET);
    // Opened and left empty, it is no edit.
    expect(saveButton()).toBeDisabled();
    expect(server.puts).toEqual([]);
  });

  it('does not open the key field again by itself after a save closed it', async () => {
    serve();
    draw();
    await ready();
    fireEvent.click(screen.getByRole('button', { name: 'Change: OpenRouter management key' }));
    change('Steps at most', '30');
    fireEvent.click(saveButton());
    await screen.findByText('Saved.');
    expect(screen.queryByLabelText('OpenRouter management key', { exact: true })).toBeNull();
    change('Steps at most', '31');
    expect(screen.queryByLabelText('OpenRouter management key', { exact: true })).toBeNull();
    expect(screen.getByRole('button', { name: 'Change: OpenRouter management key' })).toBeVisible();
  });

  it.each([
    ['refused', () => json({ error: 'refused' }, 400)],
    ['lost', () => Promise.reject<Response>(new TypeError('Failed to fetch'))],
  ])(
    'after a partial save with the next write %s, putting the cap back is an edit',
    async (_name, answer) => {
      const server = serve();
      server.answer = (url) => (url.endsWith(KEYS.management) ? answer() : undefined);
      draw();
      await ready();
      change('Monthly limit for services', '12');
      typeKey('sk-or-v1-typed');
      fireEvent.click(saveButton());
      await screen.findByRole('alert');
      expect(field('Monthly limit for services')).toHaveValue('12');
      expect(field('OpenRouter management key')).toHaveValue('sk-or-v1-typed');

      server.answer = () => undefined;
      server.puts.length = 0;
      change('Monthly limit for services', '10');
      fireEvent.click(saveButton());
      await screen.findByText('Saved.');
      expect(server.puts).toEqual([
        [`/api/settings/${KEYS.cap}`, { value: '10' }],
        [`/api/settings/${KEYS.management}`, { value: 'sk-or-v1-typed' }],
      ]);
    },
  );

  it('keeps the refused save’s message when another row is restored', async () => {
    const server = serve();
    server.answer = (url) => (url.includes('llm-profile') ? json({ error: 'no' }, 400) : undefined);
    draw();
    await ready();
    change('Steps at most', '30');
    fireEvent.click(saveButton());
    await screen.findByRole('alert');
    card().setAttribute('open', '');
    fireEvent.click(screen.getByRole('button', { name: 'Reset Monthly limit for services' }));
    await waitFor(() => {
      expect(field('Monthly limit for services')).toHaveValue('');
    });
    expect(screen.getByRole('alert')).toHaveTextContent('Not everything is confirmed as saved');
  });

  it('says the default is back when only the re-read after it failed', async () => {
    const server = serve();
    draw();
    await ready();
    server.answer = (url) =>
      url.endsWith('/api/settings') ? json({ error: 'down' }, 500) : undefined;
    card().setAttribute('open', '');
    fireEvent.click(screen.getByRole('button', { name: 'Reset Monthly limit for services' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      "The default is restored, but the settings couldn't be read again: down. Reload the page to see it.",
    );
    expect(server.deletes).toEqual([KEYS.cap]);
    expect(screen.queryByRole('button', { name: 'Reset Monthly limit for services' })).toBeNull();
  });

  it('keeps what is typed in a row while it is being restored', async () => {
    const server = serve();
    draw();
    await ready();
    let answer: (() => void) | undefined;
    server.answer = (url) =>
      url.endsWith(KEYS.cap)
        ? new Promise<Response>((resolve) => {
            answer = () => {
              resolve(new Response('{}', { status: 200 }));
            };
          })
        : undefined;
    card().setAttribute('open', '');
    fireEvent.click(screen.getByRole('button', { name: 'Reset Monthly limit for services' }));
    change('Monthly limit for services', '15');
    server.answer = () => undefined;
    await act(async () => {
      answer?.();
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(saveButton()).toBeEnabled();
    });
    expect(field('Monthly limit for services')).toHaveValue('15');
  });

  it('says a key is not set', async () => {
    const server = serve();
    server.rows.delete(KEYS.management);
    draw();
    await ready();
    expect(screen.getByText('Not set')).toBeVisible();
  });

  it('lists each key with where its value comes from, and restores one without losing edits', async () => {
    const server = serve();
    draw();
    await ready();
    const details = within(card());
    expect(details.getByText(`${KEYS.cap} · Saved here · Applies immediately`)).toBeInTheDocument();
    expect(details.getByText(`${KEYS.steps} · Default · Applies immediately`)).toBeInTheDocument();
    expect(details.getAllByText(/· (Saved here|Default) ·/)).toHaveLength(10);
    card().setAttribute('open', '');
    change('Steps at most', '40');
    fireEvent.click(details.getByRole('button', { name: 'Reset Monthly limit for services' }));
    await waitFor(() => {
      expect(field('Monthly limit for services')).toHaveValue('');
    });
    expect(server.deletes).toEqual([KEYS.cap]);
    expect(field('Steps at most')).toHaveValue(40);
    expect(card().open).toBe(true);
  });

  it('says that a default could not be restored', async () => {
    const server = serve();
    draw();
    await ready();
    server.answer = () => json({ error: 'nope' }, 500);
    card().setAttribute('open', '');
    fireEvent.click(screen.getByRole('button', { name: 'Reset Monthly limit for services' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      "Couldn't restore the default: nope",
    );
  });

  it.each([
    ['fails', () => json({}, 502), "Couldn't load the spend. Try refreshing."],
    ['never answers', () => new Promise<Response>(() => undefined), 'Loading spend…'],
  ])('keeps the form usable when the spend read %s', async (_name, spend, said) => {
    const server = serve(spend);
    draw();
    await ready();
    expect(await screen.findByText(said)).toBeInTheDocument();
    change('Steps at most', '30');
    fireEvent.click(saveButton());
    expect(await screen.findByText('Saved.')).toBeVisible();
    expect(server.puts).toHaveLength(1);
  });

  it('retries a settings read that failed', async () => {
    const server = serve();
    server.answer = (url) => (url.endsWith('/api/settings') ? json({}, 500) : undefined);
    draw();
    const retry = await screen.findByRole('button', { name: 'Retry' });
    server.answer = () => undefined;
    fireEvent.click(retry);
    expect(await ready()).toBeVisible();
  });

  it.each([
    [
      'en',
      'Reset OpenRouter management key',
      'Delete the OpenRouter management key?',
      'Cancel',
      'Delete the key',
      "can no longer create people's keys or read what was spent",
    ],
    [
      'it',
      'Ripristina Chiave di gestione di OpenRouter',
      'Eliminare la chiave di gestione di OpenRouter?',
      'Annulla',
      'Elimina la chiave',
      'non potrà più creare le chiavi delle persone né leggere quanto è stato speso',
    ],
  ])(
    'asks before deleting the management key, in %s',
    async (language, reset, title, cancel, confirm, stops) => {
      await i18n.changeLanguage(language);
      const server = serve();
      draw();
      await screen.findByLabelText(
        language === 'en' ? 'Monthly limit for services' : 'Limite mensile dei servizi',
      );
      fireEvent.click(screen.getByRole('button', { name: reset, hidden: true }));
      const question = screen.getByRole('dialog', { name: title });
      expect(question).toHaveTextContent(stops);
      fireEvent.click(within(question).getByRole('button', { name: cancel }));
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(server.deletes).toEqual([]);
      fireEvent.click(screen.getByRole('button', { name: reset, hidden: true }));
      fireEvent.click(screen.getByRole('button', { name: confirm }));
      await waitFor(() => {
        expect(server.deletes).toEqual([KEYS.management]);
      });
    },
  );

  it('speaks Italian with the plain words', async () => {
    await i18n.changeLanguage('it');
    serve();
    draw();
    await screen.findByLabelText('Limite mensile dei servizi');
    for (const words of [
      'Ultimi 12 giorni',
      'Spesa',
      'Chi ha speso di più, da sempre',
      'Per ogni risposta',
      'Chiave di gestione di OpenRouter',
      'Salvata',
    ]) {
      expect((await screen.findAllByText(words))[0]).toBeInTheDocument();
    }
    expect(field('Passaggi al massimo')).toBeVisible();
    expect(field('Tempo al massimo')).toBeVisible();
    expect(
      screen.getByRole('button', { name: 'Cambia: Chiave di gestione di OpenRouter' }),
    ).toBeVisible();
    expect(screen.getByRole('button', { name: 'Salva' })).toBeDisabled();
  });
});
