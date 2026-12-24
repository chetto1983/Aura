import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import i18n from '../../../i18n/i18n';
import { chooseOption } from '../../../test/chooseOption';
import {
  STORED_KEY,
  TYPED_KEY,
  CLOUD_URL,
  LOCAL_URL,
  KEYS,
  json,
  serve,
  draw,
  combo,
  query,
  ready,
  saveButton,
  details,
  technical,
  choose,
  pick,
  changeKey,
  back,
  question,
  plainText,
  BANNED,
} from './modelsHarness';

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
    expect(details('Service')).toHaveTextContent(/Service\s*Online/);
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
    expect(combo('Listening')).toHaveTextContent("On Aura's computer");
    expect(combo('Voice')).toHaveTextContent("On Aura's computer");
    expect(screen.queryByText('Online')).toBeNull();

    await pick('Voice', /tts\/one/);
    expect(combo('Tone of voice')).toHaveTextContent('alba');
    expect(screen.getByText('Online')).toBeVisible();

    await pick('Voice', /On Aura's computer/);
    expect(query('Tone of voice')).toBeNull();
    expect(saveButton()).toBeDisabled();
  });

  it('offers this computer for listening and voice only', async () => {
    serve();
    draw();
    await ready();
    fireEvent.click(combo('Images'));
    await screen.findByRole('option', { name: /img\/one/ });
    expect(screen.queryByRole('option', { name: /On Aura's computer/ })).toBeNull();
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
    choose("On Aura's computer");
    expect(screen.getByLabelText('Address')).toHaveValue(LOCAL_URL);
    expect(combo('Model')).toHaveTextContent('local-model');
    expect(saveButton()).toBeEnabled();
    choose('Online (OpenRouter)');
    expect(screen.getByLabelText('Address')).toHaveValue(CLOUD_URL);
    expect(combo('Model')).toHaveTextContent('cloud/model');
    expect(saveButton()).toBeDisabled();
  });

  it('counts nothing edited on the way back to a service routed by the environment', async () => {
    const server = serve({ values: { [KEYS.provider]: '' } });
    // The memory of the service differs from what runs: going back gives what runs.
    server.answer = (url) =>
      url.endsWith('llm-routes')
        ? json({
            routes: [
              { provider: 'openrouter', base_url: CLOUD_URL, model: 'cloud/other' },
              { provider: 'llamacpp', base_url: LOCAL_URL, model: 'local-model' },
            ],
          })
        : undefined;
    draw();
    await ready();
    choose("On Aura's computer");
    choose('Online (OpenRouter)');
    expect(combo('Model')).toHaveTextContent('cloud/model');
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
    choose("On Aura's computer");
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
