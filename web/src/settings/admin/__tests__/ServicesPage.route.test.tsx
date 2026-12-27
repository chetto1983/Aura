import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import {
  KEYS,
  TYPED_KEY,
  draw,
  radio,
  ready,
  saveButton,
  serve,
  technical,
} from './servicesHarness';

// The two routes of the technical card: memory's search, previewed and applied on its own, and the
// model kept for the documents, saved with "Save".

const HOSTED = { [KEYS.model]: 'emb/one' };
const MANUAL = { [KEYS.model]: 'emb/one', [KEYS.cloudURL]: 'https://emb.example' };
const embedding = (name: string) => radio(name, 'Embedding backend route');
const decision = (name: string) => radio(name, 'Decision model route');
const preview = () => screen.getByRole('button', { name: 'Preview change' });
const routePosts = () =>
  vi
    .mocked(fetch)
    .mock.calls.filter(
      ([url, init]) =>
        init?.method === 'POST' && (url as string).startsWith('/api/settings/embedding-route'),
    )
    .map(([, init]) => JSON.parse(init?.body as string) as Record<string, string>);

async function open(options: Parameters<typeof serve>[0] = {}) {
  const server = serve(options);
  draw();
  await ready();
  technical();
  return server;
}

const listed = async (label: string) => {
  await waitFor(() => {
    expect(screen.getByRole('combobox', { name: label })).toBeEnabled();
    expect(
      screen.getByRole('combobox', { name: label }).closest('[data-setting]'),
    ).toHaveTextContent('1 to choose from');
  });
  fireEvent.click(screen.getByRole('combobox', { name: label }));
};

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('ServicesPage, memory and search', () => {
  it('picks the model from the list, and this computer writes no route key on Save', async () => {
    const server = await open({ values: HOSTED });
    await listed('Embedding model');
    fireEvent.click(screen.getByRole('option', { name: /On Aura's computer/ }));
    expect(screen.getByLabelText('Embedding base URL')).toBeVisible();
    expect(saveButton()).toBeDisabled();
    fireEvent.click(preview());
    await waitFor(() => {
      expect(routePosts().map((body) => body.AURA_EMBED_MODEL)).toEqual(['']);
    });
    expect(server.puts).toEqual([]);
  });

  it('previews, confirms and applies the route with the space it was shown', async () => {
    await open();
    fireEvent.click(embedding('OpenRouter'));
    await listed('Embedding model');
    fireEvent.click(screen.getByRole('option', { name: /emb\/one/ }));
    fireEvent.click(preview());
    const card = await screen.findByRole('region', { name: 'What this change does' });
    const apply = within(card).getByRole('button', { name: 'Apply and restart' });
    expect(apply).toBeDisabled();
    fireEvent.click(within(card).getByRole('checkbox'));
    fireEvent.click(apply);
    expect(
      await screen.findByText('Saved. Restart Aura to switch to the new route.'),
    ).toBeVisible();
    expect(routePosts().at(-1)).toEqual({
      AURA_EMBED_BASE_URL: 'http://aura-llama-embed:8081',
      AURA_EMBED_MODEL: 'emb/one',
      AURA_EMBED_CLOUD_BASE_URL: '',
      confirm_space: 'es1-new',
    });
  });

  it('takes a manual address without the /v1 the client appends', async () => {
    await open({ values: HOSTED });
    fireEvent.click(embedding('Manual endpoint'));
    const base = screen.getByLabelText('Embedding cloud base URL');
    expect(base).toHaveAttribute('aria-invalid', 'true');
    expect(base).toHaveAttribute('aria-describedby', 'embedding-manual-url-error');
    expect(screen.queryByRole('button', { name: 'Preview change' })).toBeNull();
    fireEvent.change(base, { target: { value: 'https://embed.example/v1/' } });
    expect(base).not.toHaveAttribute('aria-invalid');
    fireEvent.click(preview());
    await waitFor(() => {
      expect(routePosts().map((body) => body.AURA_EMBED_CLOUD_BASE_URL)).toEqual([
        'https://embed.example',
      ]);
    });
  });

  it('drops a key typed for a manual address once the choice is no longer manual', async () => {
    serve();
    draw();
    await ready();
    technical();
    fireEvent.click(embedding('Manual endpoint'));
    fireEvent.click(screen.getByRole('button', { name: 'Change: Endpoint API key' }));
    fireEvent.change(screen.getByLabelText('Endpoint API key', { exact: true }), {
      target: { value: TYPED_KEY },
    });
    expect(saveButton()).toBeEnabled();
    fireEvent.click(embedding('Local'));
    expect(saveButton()).toBeDisabled();
  });

  it('asks for a key on a manual address only, and saves it alone, never with the route', async () => {
    const server = await open({ values: MANUAL, keyStored: true });
    fireEvent.click(embedding('Local'));
    expect(screen.queryByRole('button', { name: 'Change: Endpoint API key' })).toBeNull();
    fireEvent.click(embedding('Manual endpoint'));
    fireEvent.click(screen.getByRole('button', { name: 'Change: Endpoint API key' }));
    fireEvent.change(screen.getByLabelText('Endpoint API key', { exact: true }), {
      target: { value: TYPED_KEY },
    });
    fireEvent.click(saveButton());
    await waitFor(() => {
      expect(server.puts).toEqual([[`/api/settings/${KEYS.apiKey}`, { value: TYPED_KEY }]]);
    });
    expect(routePosts()).toEqual([]);
  });

  it('clears the hosted values on the way back to this computer', async () => {
    await open({ values: MANUAL });
    fireEvent.click(embedding('Local'));
    fireEvent.click(preview());
    await waitFor(() => {
      expect(routePosts()).toEqual([
        {
          AURA_EMBED_BASE_URL: 'http://aura-llama-embed:8081',
          AURA_EMBED_MODEL: '',
          AURA_EMBED_CLOUD_BASE_URL: '',
        },
      ]);
    });
  });
});

describe('ServicesPage, the decision model', () => {
  it('saves it as one live write, with no restart to wait for', async () => {
    const server = await open();
    await waitFor(() => {
      expect(decision('Local')).toBeEnabled();
    });
    fireEvent.click(decision('Off'));
    fireEvent.click(saveButton());
    expect(await screen.findByText('Saved.')).toBeVisible();
    expect(server.puts.map(([url]) => url)).toEqual([`/api/settings/${KEYS.decide}`]);
    expect(screen.queryByText('A change is waiting for Aura to restart.')).toBeNull();
  });

  it('cannot choose this computer where the appliance has no local model', async () => {
    await open({ localDecider: false });
    await waitFor(() => {
      expect(decision('Local')).toBeDisabled();
    });
    expect(decision('Off')).toBeChecked();
  });

  it('picks a hosted model from the list only', async () => {
    await open();
    fireEvent.click(decision('OpenRouter'));
    fireEvent.click(screen.getByRole('combobox', { name: 'Decision model' }));
    fireEvent.change(await screen.findByPlaceholderText('Search models...'), {
      target: { value: 'vendor/private-decider' },
    });
    await waitFor(() => {
      expect(screen.getByText('No published model matches.')).toBeVisible();
    });
    expect(screen.queryByText(/Use "vendor\/private-decider" as typed/)).toBeNull();
  });
});
