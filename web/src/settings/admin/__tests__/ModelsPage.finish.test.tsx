import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import i18n from '../../../i18n/i18n';
import {
  KEYS,
  LOCAL_URL,
  STORED_KEY,
  TYPED_KEY,
  changeKey,
  choose,
  combo,
  details,
  draw,
  json,
  pick,
  ready,
  saveButton,
  serve,
  technical,
} from './modelsHarness';

const deletes = () =>
  vi
    .mocked(fetch)
    .mock.calls.filter(([, init]) => init?.method === 'DELETE')
    .map(([url]) => url as string);
const resetOf = (label: string) => screen.queryByRole('button', { name: `Reset ${label}` });

afterEach(async () => {
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

describe('ModelsPage, a save that stops halfway', () => {
  it('stops at a refused batch before the image row, and saving again sends it all', async () => {
    const server = serve({ claudeKeyStored: true });
    server.answer = (url) =>
      url.endsWith('llm-profile') ? json({ error: 'batch refused' }, 400) : undefined;
    const { container } = draw();
    await ready();
    choose('Claude');
    changeKey(TYPED_KEY);
    await pick('Model', /claude-model/);
    await pick('Images', /img\/one/);
    const order = [`/api/settings/${KEYS.claude}`, '/api/settings/llm-profile'];
    const stays = () => {
      expect(combo('Model')).toHaveTextContent('claude-model');
      expect(combo('Images')).toHaveTextContent('img/one');
      expect(screen.getByLabelText('Key', { exact: true })).toHaveValue(TYPED_KEY);
      expect(saveButton()).toBeEnabled();
    };
    fireEvent.click(saveButton());
    expect(await screen.findByRole('alert')).toHaveTextContent('batch refused');
    // The key landed; the image row is after the batch and was not sent.
    expect(server.puts.map(([url]) => url)).toEqual(order);
    stays();
    expect(container.innerHTML).not.toContain(STORED_KEY);

    server.answer = () => Promise.reject(new TypeError('Failed to fetch'));
    fireEvent.click(saveButton());
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent('Failed to fetch');
    });
    expect(screen.getByRole('alert')).toHaveTextContent('Not everything is confirmed as saved');
    stays();

    server.answer = () => undefined;
    server.puts.length = 0;
    // The list was asked for while the network was gone.
    const [refresh] = screen.getAllByRole('button', { name: 'Refresh' });
    if (refresh === undefined) throw new Error('no refresh');
    fireEvent.click(refresh);
    await waitFor(() => {
      expect(screen.queryByText(/Couldn.t read the list/)).toBeNull();
      expect(screen.queryByText('Reading the list…')).toBeNull();
    });
    fireEvent.click(saveButton());
    expect(await screen.findByText('Saved.')).toBeVisible();
    expect(server.puts.map(([url]) => url)).toEqual([...order, `/api/settings/${KEYS.image}`]);
  });

  it('says a voice that was stored waits for a restart', async () => {
    let waiting = false;
    const server = serve();
    server.answer = (url, method) => {
      if (method === 'PUT' && url.endsWith(KEYS.tts)) {
        waiting = true;
        return json({});
      }
      if (method === 'PUT') return json({ error: 'no' }, 400);
      if (url === '/api/settings' && waiting) {
        return json({
          restart_required: true,
          restart_keys: [KEYS.tts],
          restart_supported: true,
          settings: [],
        });
      }
      return undefined;
    };
    draw();
    await ready();
    await pick('Voice', /tts\/one/);
    fireEvent.click(saveButton());
    await screen.findByRole('alert');
    expect(await screen.findByText('A change is waiting for Aura to restart.')).toBeVisible();
    expect(combo('Voice')).toHaveTextContent('tts/one');
  });

  it('does not leave the list being read when the service changed during a replaced key', async () => {
    const server = serve({ claudeKeyStored: true });
    const held: Record<string, () => void> = {};
    const hold = (name: string, body: unknown) =>
      new Promise<Response>((resolve) => {
        held[name] = () => {
          resolve(new Response(JSON.stringify(body), { status: 200 }));
        };
      });
    server.answer = (url) => {
      if (url.endsWith(KEYS.claude)) return hold('key', {});
      if (url.includes('provider=ollama')) return hold('list', { models: [] });
      return undefined;
    };
    draw();
    await ready();
    choose('Claude');
    changeKey(TYPED_KEY);
    fireEvent.click(saveButton());
    choose('Ollama');
    // The new service's list is on its way when the save answers.
    await waitFor(() => {
      expect(held.list).toBeDefined();
    });
    await act(async () => {
      held.key?.();
      await new Promise((resolve) => setTimeout(resolve, 50));
      held.list?.();
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
    expect(screen.getAllByRole('button', { name: 'Refresh' })[0]).toBeEnabled();
  });
});

describe('ModelsPage, the way back to a default', () => {
  it('offers none for the model and the address, and the key’s only on Claude', async () => {
    serve({ claudeKeyStored: true });
    draw();
    await ready();
    technical().setAttribute('open', '');
    expect(resetOf('Model')).toBeNull();
    expect(resetOf('Address')).toBeNull();
    expect(resetOf('Key')).toBeNull();
    choose('Claude');
    expect(resetOf('Key')).not.toBeNull();
  });

  it('asks before deleting the key, and refusing changes nothing', async () => {
    serve({ claudeKeyStored: true });
    draw();
    await ready();
    choose('Claude');
    technical().setAttribute('open', '');
    fireEvent.click(screen.getByRole('button', { name: 'Reset Key' }));
    const question = screen.getByRole('dialog', { name: 'Delete the Claude key?' });
    expect(question).toHaveTextContent(
      "Nobody's chat can use Claude until a new key is saved. The key can't be read back.",
    );
    expect(deletes()).toEqual([]);
    fireEvent.click(within(question).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(deletes()).toEqual([]);
    expect(document.body.innerHTML).not.toContain(STORED_KEY);

    fireEvent.click(screen.getByRole('button', { name: 'Reset Key' }));
    fireEvent.click(screen.getByRole('button', { name: 'Delete the key' }));
    await waitFor(() => {
      expect(deletes()).toEqual([`/api/settings/${KEYS.claude}`]);
    });
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});

describe('ModelsPage, a key being deleted', () => {
  const open = async () => {
    const server = serve({ claudeKeyStored: true });
    draw();
    await ready();
    choose('Claude');
    technical().setAttribute('open', '');
    fireEvent.click(screen.getByRole('button', { name: 'Reset Key' }));
    return server;
  };
  const keyRow = () => document.querySelector(`[data-setting=${KEYS.claude}]`);

  it('deletes once on a second press', async () => {
    await open();
    const confirm = screen.getByRole('button', { name: 'Delete the key' });
    fireEvent.click(confirm);
    fireEvent.click(confirm);
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(deletes()).toEqual([`/api/settings/${KEYS.claude}`]);
  });

  it('no longer says "Saved" when the page could not read what is left', async () => {
    const server = await open();
    server.answer = (url, method) =>
      url === '/api/settings' && method === 'GET' ? json({ error: 'down' }, 500) : undefined;
    fireEvent.click(screen.getByRole('button', { name: 'Delete the key' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('The default is restored');
    expect(keyRow()).toHaveTextContent('Needs a look');
    expect(keyRow()).not.toHaveTextContent(/Saved|Save it to see/);
  });
});

describe('ModelsPage, listening and voice', () => {
  const saved = async (server: ReturnType<typeof serve>) => {
    fireEvent.click(saveButton());
    expect(await screen.findByText('Saved.')).toBeVisible();
    return server.puts.map(([url, body]) => [url.split('/').pop(), body]);
  };

  it('clears both online models by choosing this computer, and saves the three rows', async () => {
    const server = serve({
      values: { [KEYS.stt]: 'stt/one', [KEYS.tts]: 'tts/one', [KEYS.voice]: 'alba' },
    });
    draw();
    await ready();
    await pick('Listening', /On Aura's computer/);
    await pick('Voice', /On Aura's computer/);
    expect(await saved(server)).toEqual([
      [KEYS.stt, { value: '' }],
      [KEYS.tts, { value: '' }],
      [KEYS.voice, { value: '' }],
    ]);
  });

  it('saves the tone of voice chosen beside the voice', async () => {
    const server = serve();
    draw();
    await ready();
    await pick('Voice', /tts\/one/);
    await pick('Tone of voice', /bruno/);
    expect(await saved(server)).toEqual([
      [KEYS.tts, { value: 'tts/one' }],
      [KEYS.voice, { value: 'bruno' }],
    ]);
  });

  it.each([
    ['llamacpp', LOCAL_URL],
    ['ollama', 'http://host.docker.internal:11434/v1'],
  ])('lists the online ones while the chat runs on %s', async (provider, url) => {
    serve({ values: { [KEYS.provider]: provider, [KEYS.url]: url } });
    draw();
    await ready();
    await pick('Listening', /stt\/one/);
    expect(combo('Listening')).toHaveTextContent('stt/one');
  });
});

describe('ModelsPage, plain words', () => {
  it('names where each service is', async () => {
    serve();
    draw();
    await ready();
    details('Service').setAttribute('open', '');
    expect(screen.getByRole('radio', { name: 'Online (OpenRouter)' })).toBeVisible();
    expect(screen.getByRole('radio', { name: "On Aura's computer" })).toBeVisible();
    expect(details('Service')).toHaveTextContent(/Service\s*Online \(OpenRouter\)/);
  });

  it.each([
    [false, true],
    [true, false],
  ])('asks to save the key only while it is not set (stored: %s)', async (stored, asked) => {
    serve({ claudeKeyStored: stored });
    draw();
    await ready();
    choose('Claude');
    expect(screen.getByText(/Anthropic's key for everyone's chat\./)).toBeVisible();
    expect(screen.queryByText(/Save it to see the models\./) !== null).toBe(asked);
  });

  it('says once what images and video run on', async () => {
    serve();
    draw();
    await ready();
    expect(screen.getAllByText(/with each person's own key/)).toHaveLength(1);
    expect(screen.getByText(/^Images and video run on OpenRouter/)).toBeVisible();
  });

  it('says in plain words what OpenRouter’s order changes', async () => {
    serve();
    draw();
    await ready();
    expect(technical()).toHaveTextContent('it decides which supplier is tried first');
    expect(technical().textContent).not.toMatch(/:nitro|priority/);
  });

  it('writes the lists’ prices the reader’s way', async () => {
    await i18n.changeLanguage('it');
    const server = serve();
    server.answer = (url) => {
      if (url.includes('llm-models')) {
        return json({
          models: [
            {
              id: 'cloud/model',
              context_window: 204_800,
              has_price: true,
              input_per_1m: 0.14,
              output_per_1m: 0.4,
            },
          ],
        });
      }
      if (url.includes('image-models')) {
        return json({
          models: [
            {
              kind: 'image',
              id: 'img/one',
              has_price: true,
              image_min_usd: 0.035,
              image_max_usd: 0.039,
            },
          ],
        });
      }
      if (url.includes('video-models')) {
        return json({
          models: [
            {
              kind: 'video',
              id: 'vid/one',
              has_price: true,
              second_min_usd: 0.05,
              second_max_usd: 0.05,
            },
          ],
        });
      }
      return undefined;
    };
    draw();
    await screen.findByRole('combobox', { name: 'Modello' });
    const listed = async (name: string, expected: string) => {
      await waitFor(() => {
        expect(combo(name)).toBeEnabled();
      });
      fireEvent.click(combo(name));
      await waitFor(() => {
        expect(document.body.textContent.replace(/\s/g, ' ')).toContain(expected);
      });
      expect(document.body.textContent).not.toMatch(/ ctx|\/image|\/s\b/);
      fireEvent.click(combo(name));
    };
    await listed('Modello', 'di contesto · 0,14 $ / 0,40 $');
    await listed('Immagini', '0,035 $–0,039 $ a immagine');
    await listed('Video', '0,05 $ al secondo');
  });
});
