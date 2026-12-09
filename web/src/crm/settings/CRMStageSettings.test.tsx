import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CRMStageSettings } from './CRMStageSettings';
import i18n from '@/i18n/i18n';

const STAGES = [
  { id: 'pro', name: 'Prospezione', color: '#9b69ff', description: null, records: 3 },
  { id: 'qua', name: 'Qualificazione', color: null, description: null, records: 0 },
  { id: 'neg', name: 'Negoziazione', color: null, description: null, records: 2 },
];

interface Sent {
  readonly method: string;
  readonly body: unknown;
}

// /api/me and the stage settings route at the fetch boundary. A PUT answers `put`.
function stubServer(
  admin: boolean,
  put: { status: number; body: unknown },
  stored: { options: typeof STAGES } = { options: STAGES },
) {
  const sent: Sent[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      const method = init?.method ?? 'GET';
      if (url.endsWith('/api/me'))
        return Promise.resolve(
          new Response(
            JSON.stringify({
              identity_id: 'id-1',
              name: 'operator',
              capabilities: admin ? ['identity.create'] : ['agent.run'],
            }),
          ),
        );
      if (url.endsWith('/api/crm/settings/stages')) {
        sent.push({
          method,
          body: JSON.parse(typeof init?.body === 'string' ? init.body : 'null') as unknown,
        });
        if (method === 'PUT')
          return Promise.resolve(new Response(JSON.stringify(put.body), { status: put.status }));
        return Promise.resolve(
          new Response(JSON.stringify({ data: { colors: true, options: stored.options } })),
        );
      }
      return Promise.resolve(new Response('{}', { status: 404 }));
    }),
  );
  return sent;
}

function renderSettings() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <CRMStageSettings />
    </QueryClientProvider>,
  );
  return client;
}

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('CRMStageSettings', () => {
  it('is not offered to a member', async () => {
    const sent = stubServer(false, { status: 200, body: {} });
    renderSettings();
    await waitFor(() => {
      expect(vi.mocked(fetch)).toHaveBeenCalled();
    });
    expect(screen.queryByRole('button', { name: 'Fasi' })).toBeNull();
    expect(sent).toEqual([]);
  });

  it('renames, reorders, adds and removes, moving the removed stage’s deals', async () => {
    const sent = stubServer(true, {
      status: 200,
      body: { data: { colors: true, options: STAGES } },
    });
    renderSettings();
    fireEvent.click(await screen.findByRole('button', { name: 'Fasi' }));
    fireEvent.change(await screen.findByRole('textbox', { name: 'Nome della fase 1' }), {
      target: { value: 'Primo contatto' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Sposta su Qualificazione' }));
    fireEvent.change(screen.getByRole('textbox', { name: 'Nuova fase' }), {
      target: { value: 'Firmato' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Aggiungi' }));
    fireEvent.click(screen.getByRole('button', { name: 'Togli Negoziazione' }));

    expect(screen.getByText('«Negoziazione» ha 2 trattative: spostale in')).toBeTruthy();
    expect(screen.getByText('Scegli dove vanno le trattative di ogni fase tolta.')).toBeTruthy();
    const save = screen.getByRole('button', { name: 'Salva' });
    expect((save as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(
      screen.getByRole('combobox', { name: 'Dove vanno le trattative di Negoziazione' }),
    );
    fireEvent.click(await screen.findByRole('option', { name: 'Primo contatto' }));
    fireEvent.click(save);

    // The save refetches the stages afterwards, so the PUT is not necessarily the last call.
    await waitFor(() => {
      expect(sent.some((call) => call.method === 'PUT')).toBe(true);
    });
    expect(sent.filter((call) => call.method === 'PUT').map((call) => call.body)).toEqual([
      {
        options: [
          { id: 'qua', name: 'Qualificazione', was: 'Qualificazione' },
          { id: 'pro', name: 'Primo contatto', was: 'Prospezione' },
          { name: 'Firmato' },
        ],
        removed: ['neg'],
        replacements: { neg: 'pro' },
      },
    ]);
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
  });

  it('shows the CRM’s reason when it refuses the change, and stays open', async () => {
    stubServer(true, {
      status: 422,
      body: { error: 'crm_refused', message: 'Le fasi sono cambiate nel frattempo.' },
    });
    renderSettings();
    fireEvent.click(await screen.findByRole('button', { name: 'Fasi' }));
    fireEvent.change(await screen.findByRole('textbox', { name: 'Nome della fase 2' }), {
      target: { value: 'Qualifica' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    expect(
      await screen.findByText(
        'Il CRM ha rifiutato la richiesta: Le fasi sono cambiate nel frattempo.',
      ),
    ).toBeTruthy();
    expect(screen.getByRole('dialog')).toBeTruthy();
  });

  it('saves against the list it opened on, not one refetched while it was open', async () => {
    const stored = { options: STAGES };
    const sent = stubServer(
      true,
      { status: 200, body: { data: { colors: true, options: STAGES } } },
      stored,
    );
    const client = renderSettings();
    fireEvent.click(await screen.findByRole('button', { name: 'Fasi' }));
    const first = await screen.findByRole('textbox', { name: 'Nome della fase 1' });
    // Another administrator renames the first stage and adds one while the dialog is open.
    stored.options = [
      { id: 'pro', name: 'Contatto', color: null, description: null, records: 3 },
      ...STAGES.slice(1),
      { id: 'fir', name: 'Firmato', color: null, description: null, records: 0 },
    ];
    await act(() => client.invalidateQueries());
    await waitFor(() => {
      expect(sent.filter((call) => call.method === 'GET')).toHaveLength(2);
    });
    fireEvent.change(screen.getByRole('textbox', { name: 'Nome della fase 2' }), {
      target: { value: 'Qualifica' },
    });
    expect((first as HTMLInputElement).value).toBe('Prospezione');
    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent.some((call) => call.method === 'PUT')).toBe(true);
    });
    expect(sent.find((call) => call.method === 'PUT')?.body).toEqual({
      options: [
        { id: 'pro', name: 'Prospezione', was: 'Prospezione' },
        { id: 'qua', name: 'Qualifica', was: 'Qualificazione' },
        { id: 'neg', name: 'Negoziazione', was: 'Negoziazione' },
      ],
      removed: [],
      replacements: {},
    });
  });

  it('opens each time on a fresh read, not on the list an earlier opening cached', async () => {
    const stored = { options: STAGES };
    stubServer(true, { status: 200, body: {} }, stored);
    renderSettings();
    fireEvent.click(await screen.findByRole('button', { name: 'Fasi' }));
    await screen.findByRole('textbox', { name: 'Nome della fase 1' });
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    stored.options = [
      { id: 'pro', name: 'Contatto', color: null, description: null, records: 3 },
      ...STAGES.slice(1),
    ];
    fireEvent.click(screen.getByRole('button', { name: 'Fasi' }));
    const first = await screen.findByRole<HTMLInputElement>('textbox', {
      name: 'Nome della fase 1',
    });
    expect(first.value).toBe('Contatto');
  });

  it('recolours a stage from the palette, sending only the colour that changed', async () => {
    const sent = stubServer(true, {
      status: 200,
      body: { data: { colors: true, options: STAGES } },
    });
    renderSettings();
    fireEvent.click(await screen.findByRole('button', { name: 'Fasi' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Colore di Qualificazione' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Verde' }));
    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent.some((call) => call.method === 'PUT')).toBe(true);
    });
    expect(sent.find((call) => call.method === 'PUT')?.body).toEqual({
      options: [
        { id: 'pro', name: 'Prospezione', was: 'Prospezione' },
        { id: 'qua', name: 'Qualificazione', was: 'Qualificazione', color: '#05d17e' },
        { id: 'neg', name: 'Negoziazione', was: 'Negoziazione' },
      ],
      removed: [],
      replacements: {},
    });
  });

  it('saves a stage’s description from the dialog', async () => {
    const sent = stubServer(true, {
      status: 200,
      body: { data: { colors: true, options: STAGES } },
    });
    renderSettings();
    fireEvent.click(await screen.findByRole('button', { name: 'Fasi' }));
    const description = await screen.findByRole('textbox', { name: 'Descrizione di Prospezione' });
    expect((description as HTMLTextAreaElement).maxLength).toBe(500);
    fireEvent.change(description, { target: { value: 'Ricerca di un nuovo cliente.' } });
    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent.some((call) => call.method === 'PUT')).toBe(true);
    });
    expect(sent.find((call) => call.method === 'PUT')?.body).toEqual({
      options: [
        {
          id: 'pro',
          name: 'Prospezione',
          was: 'Prospezione',
          description: 'Ricerca di un nuovo cliente.',
        },
        { id: 'qua', name: 'Qualificazione', was: 'Qualificazione' },
        { id: 'neg', name: 'Negoziazione', was: 'Negoziazione' },
      ],
      removed: [],
      replacements: {},
    });
  });
});
