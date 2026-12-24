import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactElement } from 'react';
import '../../i18n/i18n';
import { ModelSettingsPanel } from '../ModelSettingsPanel';
import { REASONING_CAPABILITIES_QUERY_KEY } from '../../chat/composer/useReasoningCapabilities';

const SETTINGS_BODY = {
  restart_required: true,
  settings: [
    {
      key: 'AURA_LLM_MODEL',
      label: 'Primary LLM model',
      kind: 'string',
      secret: false,
      value: 'deepseek/deepseek-v4-flash:nitro',
      has_value: true,
      overridden: true,
    },
    {
      key: 'AURA_LLM_BASE_URL',
      label: 'Primary LLM base URL',
      kind: 'string',
      secret: false,
      value: 'https://openrouter.ai/api/v1',
      has_value: true,
      overridden: false,
    },
    {
      key: 'AURA_OPENROUTER_MANAGEMENT_KEY',
      label: 'OpenRouter management key',
      kind: 'string',
      secret: true,
      value: 'sk-should-never-render',
      has_value: true,
      overridden: true,
    },
    {
      key: 'AURA_LLM_MAX_TOKENS',
      label: 'Max response tokens',
      kind: 'int',
      secret: false,
      value: '4096',
      has_value: true,
      overridden: false,
    },
    {
      key: 'AURA_MODEL_CONTEXT_WINDOW',
      label: 'Context window tokens',
      kind: 'int',
      secret: false,
      value: '1000000',
      has_value: true,
      overridden: false,
    },
    {
      key: 'AURA_MODEL_MAX_OUTPUT_TOKENS',
      label: 'Reserved output tokens',
      kind: 'int',
      secret: false,
      value: '32768',
      has_value: true,
      overridden: false,
    },
  ],
};

const LOAD_ERROR_TEXT = "Couldn't load runtime settings. Check the server and try again.";

interface RawSetting {
  readonly key: string;
  readonly label?: string;
  readonly kind?: 'string' | 'bool' | 'int';
  readonly secret?: boolean;
  readonly value?: string;
  readonly has_value?: boolean;
  readonly overridden?: boolean;
}

function buildItem(raw: RawSetting) {
  return {
    key: raw.key,
    label: raw.label ?? raw.key,
    kind: raw.kind ?? 'string',
    secret: raw.secret ?? false,
    value: raw.value ?? '',
    has_value: raw.has_value ?? false,
    overridden: raw.overridden ?? false,
  };
}

function settingsBody(items: ReturnType<typeof buildItem>[], restartRequired = false) {
  return { restart_required: restartRequired, settings: items };
}

function jsonResponse(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

function urlOf(input: RequestInfo | URL): string {
  return typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
}

function renderPanel(
  panel: ReactElement,
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } }),
) {
  return render(<QueryClientProvider client={client}>{panel}</QueryClientProvider>);
}

async function expectResetClears(targetKey: string) {
  const calls: string[] = [];
  let getCount = 0;
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = urlOf(input);
      const method = init?.method ?? 'GET';
      calls.push(`${method} ${url}`);
      if (method === 'DELETE') {
        return Promise.resolve(
          jsonResponse({ key: targetKey, deleted: true, restart_required: false }),
        );
      }
      getCount += 1;
      return Promise.resolve(
        jsonResponse(
          settingsBody([
            buildItem({ key: targetKey, value: 'x', has_value: true, overridden: getCount === 1 }),
          ]),
        ),
      );
    }),
  );

  renderPanel(<ModelSettingsPanel groups={['routing', 'backends']} />);
  await screen.findByRole('heading', { name: 'Model routing' });
  fireEvent.click(screen.getByRole('button', { name: 'Reset' }));
  await waitFor(() => {
    expect(screen.queryByRole('button', { name: 'Reset' })).toBeNull();
  });
  expect(calls).toContain(`DELETE /api/settings/${targetKey}`);
}

describe('ModelSettingsPanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  // Regression, found live 2026-07-27: pressing Cloud moved AURA_LLM_BASE_URL to
  // OpenRouter and left AURA_LLM_PROVIDER on its previous value, so the daemon booted
  // the llama.cpp adapter against the OpenRouter endpoint. Settings rows overlay the
  // process env at boot and outrank .env and ~/.aura/llm.json, so nothing downstream
  // could correct it. Every route button must move provider, URL, and model together.
  it.each([
    {
      button: 'Cloud',
      baseURL: 'https://openrouter.ai/api/v1',
      provider: 'openrouter',
      model: 'deepseek/deepseek-v4-flash:nitro',
    },
    {
      button: 'Local',
      baseURL: 'http://aura-llm:8084/v1',
      provider: 'llamacpp',
      model: 'gemma-4-12b',
    },
    {
      button: 'Ollama',
      baseURL: 'http://host.docker.internal:11434/v1',
      provider: 'ollama',
      model: 'gemma4:31b-cloud',
    },
  ])('the $button button writes the provider alongside the base URL', async (route) => {
    const calls: { url: string; method: string; body: string | undefined }[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = urlOf(input);
        const method = init?.method ?? 'GET';
        calls.push({ url, method, body: typeof init?.body === 'string' ? init.body : undefined });
        if (method === 'PUT') return Promise.resolve(jsonResponse({ ok: true }));
        return Promise.resolve(jsonResponse(SETTINGS_BODY));
      }),
    );

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const invalidate = vi.spyOn(client, 'invalidateQueries');
    renderPanel(
      <ModelSettingsPanel groups={['routing', 'backends']} onComplete={vi.fn()} />,
      client,
    );
    await screen.findByRole('heading', { name: 'Model routing' });

    // Scoped to its group: the embedding backend control publishes a 'Local' route of its
    // own, so a panel-wide query by name is ambiguous. A screen reader is not — each control
    // is a role="radiogroup" with its own aria-label.
    const providerRoutes = within(
      screen.getByRole('radiogroup', { name: 'Primary model provider' }),
    );
    fireEvent.click(providerRoutes.getByRole('radio', { name: route.button }));
    fireEvent.click(screen.getByRole('button', { name: 'Save runtime settings' }));

    expect(await screen.findByText('Runtime settings saved.')).toBeTruthy();
    const puts = calls.filter((call) => call.method === 'PUT');
    expect(puts).toHaveLength(1);
    expect(puts[0]?.url).toBe('/api/settings/llm-profile');
    const payload = JSON.parse(puts[0]?.body ?? '{}') as {
      settings?: Record<string, string>;
    };
    expect(payload.settings?.AURA_LLM_PROVIDER).toBe(route.provider);
    if (payload.settings?.AURA_LLM_MODEL !== undefined) {
      expect(payload.settings.AURA_LLM_MODEL).toBe(route.model);
    }
    // The base URL is written only when the button actually moves it. The fixture is
    // already on cloud, so pressing Cloud writes the provider ALONE — which is the live
    // shape of the bug: the operator's base URL was right and the provider was stale.
    if (payload.settings?.AURA_LLM_BASE_URL !== undefined) {
      expect(payload.settings.AURA_LLM_BASE_URL).toBe(route.baseURL);
    }
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['me'] });
    expect(invalidate).toHaveBeenCalledWith({ queryKey: REASONING_CAPABILITIES_QUERY_KEY });
  });

  it('recovers from a load error via retry and surfaces a failing reload', async () => {
    let getCount = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = urlOf(input);
        if (url === '/api/settings') {
          getCount += 1;
          if (getCount <= 2) {
            return Promise.resolve(new Response('boom', { status: 500 }));
          }
          return Promise.resolve(jsonResponse(SETTINGS_BODY));
        }
        return Promise.resolve(jsonResponse(SETTINGS_BODY));
      }),
    );

    renderPanel(<ModelSettingsPanel groups={['routing', 'backends']} />);

    expect(await screen.findByText(LOAD_ERROR_TEXT)).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await waitFor(() => {
      expect(getCount).toBe(2);
    });
    expect(await screen.findByText(LOAD_ERROR_TEXT)).toBeTruthy();

    fireEvent.click(await screen.findByRole('button', { name: 'Retry' }));
    expect(await screen.findByRole('heading', { name: 'Model routing' })).toBeTruthy();
  });

  // REWRITTEN: this edited the services key, which Aura now mints and the API refuses to write,
  // so the form no longer shows it. The secret the routing form still edits is the management
  // key, which is outside the hot profile batch and is saved as its own row.
  it('toggles the cloud provider, edits the management key, then saves it as its own row', async () => {
    const calls: { url: string; method: string; body: string | undefined }[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = urlOf(input);
        const method = init?.method ?? 'GET';
        calls.push({ url, method, body: typeof init?.body === 'string' ? init.body : undefined });
        if (method === 'PUT') {
          return Promise.resolve(jsonResponse({ ok: true }));
        }
        return Promise.resolve(jsonResponse(SETTINGS_BODY));
      }),
    );

    renderPanel(<ModelSettingsPanel groups={['routing', 'backends']} onComplete={vi.fn()} />);
    await screen.findByRole('heading', { name: 'Model routing' });

    fireEvent.click(screen.getByRole('radio', { name: 'Cloud' }));
    fireEvent.change(screen.getByLabelText('OpenRouter management key'), {
      target: { value: 'sk-or-v1-mgmt' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save runtime settings' }));

    expect(await screen.findByText('Runtime settings saved.')).toBeTruthy();
    const puts = calls.filter((call) => call.method === 'PUT');
    expect(
      puts.some(
        (call) =>
          call.url === '/api/settings/AURA_OPENROUTER_MANAGEMENT_KEY' &&
          call.body === JSON.stringify({ value: 'sk-or-v1-mgmt' }),
      ),
    ).toBe(true);
    expect(puts.some((call) => call.body?.includes('OPENROUTER_API_KEY') === true)).toBe(false);
    expect(screen.queryByLabelText('OpenRouter API key')).toBeNull();
  });

  it('invokes onComplete from Continue and Skip when nothing changed', async () => {
    const onComplete = vi.fn();
    const calls: string[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${urlOf(input)}`);
        return Promise.resolve(jsonResponse(SETTINGS_BODY));
      }),
    );

    renderPanel(<ModelSettingsPanel groups={['routing', 'backends']} onComplete={onComplete} />);
    await screen.findByRole('heading', { name: 'Model routing' });

    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => {
      expect(onComplete).toHaveBeenCalledTimes(1);
    });

    fireEvent.click(screen.getByRole('button', { name: 'Skip runtime setup' }));
    await waitFor(() => {
      expect(onComplete).toHaveBeenCalledTimes(2);
    });

    expect(calls.filter((call) => call.startsWith('PUT')).length).toBe(0);
  });

  // REWRITTEN, not adjusted: this test asserted that a failed SAVE renders the failed-LOAD
  // alert, i.e. it pinned the defect. That alert replaces the whole panel, so the operator
  // lost every edit they had just typed and was told the settings could not be loaded — an
  // operation that had in fact succeeded. It now asserts the behaviour a save failure owes
  // the operator: the form survives, and the failure is reported as a save failure.
  it('reports a failed save without destroying the form or blaming the load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
        if ((init?.method ?? 'GET') === 'PUT') {
          return Promise.resolve(new Response('nope', { status: 500 }));
        }
        return Promise.resolve(jsonResponse(SETTINGS_BODY));
      }),
    );

    renderPanel(<ModelSettingsPanel groups={['routing', 'backends']} />);
    await screen.findByRole('heading', { name: 'Model routing' });

    fireEvent.change(screen.getByLabelText('Primary base URL'), {
      target: { value: 'http://aura-llm:8084/v1' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save runtime settings' }));

    const alert = await screen.findByRole('alert');
    // A non-JSON body leaves only the status, which is still better than silence.
    expect(alert.textContent).toContain('500');
    expect(screen.queryByText(LOAD_ERROR_TEXT)).toBeNull();
    expect(screen.getByDisplayValue('http://aura-llm:8084/v1')).toBeTruthy();
  });

  it('resets an overridden setting, shows a spinner, and ignores concurrent resets', async () => {
    let resolveDelete: ((response: Response) => void) | undefined;
    const deletePromise = new Promise<Response>((resolve) => {
      resolveDelete = resolve;
    });
    const calls: string[] = [];
    let getCount = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = urlOf(input);
        const method = init?.method ?? 'GET';
        calls.push(`${method} ${url}`);
        if (method === 'DELETE') {
          return deletePromise;
        }
        // Only the settings list proves the post-reset reload: route memory and the model
        // catalogues are separate GETs on their own schedules.
        if (url === '/api/settings') getCount += 1;
        return Promise.resolve(jsonResponse(SETTINGS_BODY));
      }),
    );

    renderPanel(<ModelSettingsPanel groups={['routing', 'backends']} />);
    await screen.findByRole('heading', { name: 'Model routing' });

    const resetButtons = screen.getAllByRole('button', { name: 'Reset' });
    expect(resetButtons.length).toBeGreaterThanOrEqual(2);
    const [firstReset, secondReset] = resetButtons;
    if (firstReset === undefined || secondReset === undefined) {
      throw new Error('expected at least two Reset buttons');
    }

    fireEvent.click(firstReset);
    // Scoped to the button: the model picker's Refresh spins too while its catalogue probe waits.
    expect(within(firstReset).getByTestId('spinner')).toBeTruthy();
    expect(firstReset.hasAttribute('disabled')).toBe(true);

    fireEvent.click(secondReset);
    expect(calls.filter((call) => call.startsWith('DELETE')).length).toBe(1);

    resolveDelete?.(
      jsonResponse({ key: 'AURA_LLM_MODEL', deleted: true, restart_required: false }),
    );
    await waitFor(() => {
      expect(getCount).toBe(2);
      const resetAfterReload = screen.getAllByRole('button', { name: 'Reset' })[0];
      if (resetAfterReload === undefined) throw new Error('expected Reset after reload');
      expect(resetAfterReload.hasAttribute('disabled')).toBe(false);
      expect(within(resetAfterReload).queryByTestId('spinner')).toBeNull();
    });
    expect(calls.filter((call) => call.startsWith('DELETE')).length).toBe(1);
  });

  // The embedding route rows have no Reset: the daemon writes them only as a set, after the
  // route's preview. Another backend row stands for "a backend resets".
  it('resets an overridden backend setting', async () => {
    await expectResetClears('AURA_STT_CLOUD_MODEL');
  });

  it('shows the saving spinner and ignores clicks while a save is in flight', async () => {
    let resolvePut: ((response: Response) => void) | undefined;
    const putPromise = new Promise<Response>((resolve) => {
      resolvePut = resolve;
    });
    const calls: string[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const method = init?.method ?? 'GET';
        calls.push(`${method} ${urlOf(input)}`);
        if (method === 'PUT') {
          return putPromise;
        }
        return Promise.resolve(jsonResponse(SETTINGS_BODY));
      }),
    );

    renderPanel(<ModelSettingsPanel groups={['routing', 'backends']} />);
    await screen.findByRole('heading', { name: 'Model routing' });

    fireEvent.change(screen.getByLabelText('Primary base URL'), {
      target: { value: 'http://aura-llm:8084/v1' },
    });
    const saveButton = screen.getByRole('button', { name: 'Save runtime settings' });
    fireEvent.click(saveButton);
    expect(saveButton.getAttribute('aria-busy')).toBe('true');
    expect(saveButton.hasAttribute('disabled')).toBe(true);
    expect(within(saveButton).getByTestId('spinner')).toBeTruthy();

    fireEvent.click(saveButton);

    resolvePut?.(jsonResponse({ ok: true }));
    expect(await screen.findByText('Runtime settings saved.')).toBeTruthy();
    expect(calls.filter((call) => call.startsWith('PUT')).length).toBe(1);
    await waitFor(() => {
      const savedButton = screen.getByRole('button', { name: 'Save runtime settings' });
      expect(savedButton.getAttribute('aria-busy')).toBe('false');
      expect(savedButton.hasAttribute('disabled')).toBe(false);
      expect(within(savedButton).queryByTestId('spinner')).toBeNull();
    });
  });

  it('skips the ready state when a settings load resolves after unmount', async () => {
    let resolveGet: ((response: Response) => void) | undefined;
    const getPromise = new Promise<Response>((resolve) => {
      resolveGet = resolve;
    });
    vi.stubGlobal(
      'fetch',
      vi.fn(() => getPromise),
    );

    const { unmount } = renderPanel(<ModelSettingsPanel groups={['routing', 'backends']} />);
    unmount();
    await act(async () => {
      resolveGet?.(jsonResponse(SETTINGS_BODY));
      await getPromise;
    });

    expect(screen.queryByRole('heading', { name: 'Model routing' })).toBeNull();
  });

  it('skips the error state when a settings load fails after unmount', async () => {
    let rejectGet: ((reason: Error) => void) | undefined;
    const getPromise = new Promise<Response>((_resolve, reject) => {
      rejectGet = reject;
    });
    vi.stubGlobal(
      'fetch',
      vi.fn(() => getPromise),
    );

    const { unmount } = renderPanel(<ModelSettingsPanel groups={['routing', 'backends']} />);
    unmount();
    await act(async () => {
      rejectGet?.(new Error('boom'));
      await getPromise.catch(() => undefined);
    });

    expect(screen.queryByText(LOAD_ERROR_TEXT)).toBeNull();
  });

  it('a rejected save keeps the form, shows the server reason, and does not claim a load error', async () => {
    // The panel used to answer a failed save with setLoadStatus('error'), which swapped the
    // whole form for the "couldn't LOAD settings" alert: the operator's edits were destroyed
    // and the message blamed the wrong operation. The server's reason was dropped too, so
    // nothing said WHICH value was rejected.
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if ((init?.method ?? 'GET') === 'PUT') {
          return Promise.resolve(
            new Response(JSON.stringify({ error: 'AURA_LLM_BASE_URL must be a URL' }), {
              status: 400,
              headers: { 'Content-Type': 'application/json' },
            }),
          );
        }
        void urlOf(input);
        return Promise.resolve(jsonResponse(SETTINGS_BODY));
      }),
    );

    renderPanel(<ModelSettingsPanel groups={['routing', 'backends']} />);
    const field = await screen.findByLabelText('Primary base URL');
    fireEvent.change(field, { target: { value: 'http://first' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save runtime settings' }));

    const alert = await screen.findByRole('alert');
    // The server's own words, so the rejected value can actually be corrected.
    expect(alert.textContent).toContain('AURA_LLM_BASE_URL must be a URL');
    // Not the load-error alert, and the form is still standing with the edit intact.
    expect(screen.queryByText(LOAD_ERROR_TEXT)).toBeNull();
    expect(screen.getByDisplayValue('http://first')).toBeTruthy();
  });

  it('clears the save error once the operator edits again', async () => {
    let failNext = true;
    vi.stubGlobal(
      'fetch',
      vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
        if ((init?.method ?? 'GET') === 'PUT' && failNext) {
          return Promise.resolve(
            new Response(JSON.stringify({ error: 'nope' }), {
              status: 400,
              headers: { 'Content-Type': 'application/json' },
            }),
          );
        }
        return Promise.resolve(jsonResponse(SETTINGS_BODY));
      }),
    );

    renderPanel(<ModelSettingsPanel groups={['routing', 'backends']} />);
    const field = await screen.findByLabelText('Primary base URL');
    fireEvent.change(field, { target: { value: 'http://first' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save runtime settings' }));
    await screen.findByRole('alert');

    failNext = false;
    fireEvent.change(screen.getByDisplayValue('http://first'), {
      target: { value: 'http://next' },
    });
    await waitFor(() => {
      expect(screen.queryByRole('alert')).toBeNull();
    });
  });
});

describe('ModelSettingsPanel while something is on its way', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  function serveHeld(held: 'PUT' | 'DELETE') {
    let release: (() => void) | undefined;
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const method = init?.method ?? 'GET';
        if (method === held) {
          return new Promise<Response>((resolve) => {
            release = () => {
              resolve(jsonResponse({}));
            };
          });
        }
        if (urlOf(input) !== '/api/settings') {
          return Promise.resolve(jsonResponse({ models: [], routes: [] }));
        }
        return Promise.resolve(jsonResponse(SETTINGS_BODY));
      }),
    );
    return () => {
      release?.();
    };
  }

  const tokens = () => screen.getByLabelText('OpenRouter: sort providers by');
  const model = () => screen.getByLabelText('Primary base URL');
  const save = () => screen.getByRole('button', { name: 'Save runtime settings' });

  it('does not say saved over what was typed while the save was on its way', async () => {
    const release = serveHeld('PUT');
    renderPanel(<ModelSettingsPanel groups={['routing']} />);
    await screen.findByRole('heading', { name: 'Model routing' });
    fireEvent.change(model(), { target: { value: 'http://one/v1' } });
    fireEvent.click(save());
    fireEvent.change(model(), { target: { value: 'http://two/v1' } });
    await act(async () => {
      release();
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(save()).toBeEnabled();
    });
    expect(model()).toHaveValue('http://two/v1');
    expect(screen.queryByText('Runtime settings saved.')).toBeNull();
    expect(tokens()).toBeTruthy();
  });

  it('cannot save while a row is being restored', async () => {
    serveHeld('DELETE');
    renderPanel(<ModelSettingsPanel groups={['routing']} />);
    await screen.findByRole('heading', { name: 'Model routing' });
    const reset = screen.getAllByRole('button', { name: 'Reset' })[0];
    if (reset === undefined) throw new Error('expected a Reset button');
    fireEvent.click(reset);
    expect(save()).toBeDisabled();
  });
});
