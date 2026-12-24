import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import { ModelSettingsPanel } from '../ModelSettingsPanel';

// The first run's form while a save or a reset is on its way.

function row(key: string, value: string, overridden = false) {
  return { key, label: key, kind: 'string', secret: false, value, has_value: true, overridden };
}

const SETTINGS_BODY = {
  restart_required: false,
  settings: [
    row('AURA_LLM_MODEL', 'z-ai/glm-5.3', true),
    row('AURA_LLM_BASE_URL', 'https://openrouter.ai/api/v1'),
  ],
};

function jsonResponse(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

function renderPanel() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <ModelSettingsPanel groups={['routing']} />
    </QueryClientProvider>,
  );
}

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
        if (input !== '/api/settings') {
          return Promise.resolve(jsonResponse({ models: [], routes: [] }));
        }
        return Promise.resolve(jsonResponse(SETTINGS_BODY));
      }),
    );
    return () => {
      release?.();
    };
  }

  const address = () => screen.getByLabelText('Primary base URL');
  const save = () => screen.getByRole('button', { name: 'Save runtime settings' });

  it('does not say saved over what was typed while the save was on its way', async () => {
    const release = serveHeld('PUT');
    renderPanel();
    await screen.findByRole('heading', { name: 'Model routing' });
    fireEvent.change(address(), { target: { value: 'http://one/v1' } });
    fireEvent.click(save());
    fireEvent.change(address(), { target: { value: 'http://two/v1' } });
    await act(async () => {
      release();
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(save()).toBeEnabled();
    });
    expect(address()).toHaveValue('http://two/v1');
    expect(screen.queryByText('Runtime settings saved.')).toBeNull();
  });

  it('cannot save while a row is being restored', async () => {
    serveHeld('DELETE');
    renderPanel();
    await screen.findByRole('heading', { name: 'Model routing' });
    const reset = screen.getAllByRole('button', { name: 'Reset' })[0];
    if (reset === undefined) throw new Error('expected a Reset button');
    fireEvent.click(reset);
    expect(save()).toBeDisabled();
  });
});
