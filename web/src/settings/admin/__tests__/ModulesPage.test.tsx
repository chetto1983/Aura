import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../../i18n/i18n';
import type { ModuleStatus } from '../../modulesApi';
import { ModulesPage } from '../ModulesPage';

const CODE = '3f0c8a52-6a0e-4d61-9d8e-0d6a4f1f7b11';
const TRIAL: ModuleStatus = {
  name: 'crm',
  on: true,
  allowed: true,
  reason: 'trial',
  until: '2027-01-26T09:00:00Z',
  state: 'running',
};

let page: { installation: string; customer: string; modules: ModuleStatus[] };
let puts: [string, unknown][];
let refuse: Response | undefined;
let read: number;

const crm = (change: Partial<ModuleStatus>) => {
  page.modules = [{ ...TRIAL, ...change }];
};

beforeEach(async () => {
  await i18n.changeLanguage('it');
  page = { installation: CODE, customer: '', modules: [TRIAL] };
  puts = [];
  refuse = undefined;
  read = 200;
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method !== 'PUT') {
        return Promise.resolve(new Response(JSON.stringify(page), { status: read }));
      }
      puts.push([url, JSON.parse(init.body as string)]);
      return Promise.resolve(refuse ?? new Response(null, { status: 204 }));
    }),
  );
});

afterEach(async () => {
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

function draw() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidated = vi.spyOn(client, 'invalidateQueries');
  render(
    <QueryClientProvider client={client}>
      <ModulesPage />
    </QueryClientProvider>,
  );
  return { invalidated };
}

const toggle = () => screen.findByRole('switch', { name: 'CRM' });

describe('a module’s row', () => {
  it('says what it is and until when it may be on', async () => {
    draw();
    const own = await toggle();
    expect(own).toBeChecked();
    expect(own).toHaveAccessibleDescription(
      'Aziende, persone, trattative e attività del team. In prova fino al 25 gennaio 2027.',
    );
  });

  it('turns off, and the cockpit reads again which pages it lists', async () => {
    const { invalidated } = draw();
    fireEvent.click(await toggle());
    crm({ on: false, state: 'running' });
    await waitFor(() => {
      expect(puts).toEqual([['/api/admin/modules/crm', { on: false }]]);
    });
    await waitFor(async () => {
      expect(await toggle()).toHaveAccessibleDescription(/Si sta spegnendo\.$/);
    });
    expect(invalidated).toHaveBeenCalledWith({ queryKey: ['me'] });
  });

  it.each([
    [{ state: 'stopped' }, /Si sta accendendo/],
    [{ state: 'starting' }, /Si sta accendendo/],
    [{ state: 'missing' }, /non è installato/],
    [{ state: 'start_failed' }, /non è partito/],
    [{ state: 'unknown' }, /In prova fino al/],
    [{ reason: 'grace' }, /scaduta\. Vale ancora fino al 25 gennaio 2027/],
    [{ reason: 'licensed' }, /nella licenza fino al 25 gennaio 2027/],
    [
      { reason: 'licensed', until: new Date(2027, 11, 31, 23, 59, 59).toISOString() },
      /nella licenza fino al 31 dicembre 2027/,
    ],
    [{ on: false, state: 'starting' }, /Si sta spegnendo/],
  ] as const)('with %j says %s', async (change, sentence) => {
    crm(change);
    draw();
    expect(await toggle()).toHaveAccessibleDescription(sentence);
  });

  it('cannot be turned on when it is not allowed, and says why', async () => {
    const { until: _until, ...rest } = TRIAL;
    page.modules = [{ ...rest, on: false, allowed: false, reason: 'none', state: 'stopped' }];
    draw();
    const own = await toggle();
    expect(own).toBeDisabled();
    expect(own).not.toBeChecked();
    expect(own).toHaveAccessibleDescription(/La prova è finita: serve una licenza\.$/);
  });

  it('says a switch that did not take, and shows the module as it is', async () => {
    refuse = new Response('{"error":"modules_unavailable"}', { status: 502 });
    draw();
    fireEvent.click(await toggle());
    expect(await screen.findByRole('alert')).toHaveTextContent('Non sono riuscita a cambiarlo');
    expect(await toggle()).toBeChecked();
  });
});

describe('the licence', () => {
  it('shows the code to give, and copies it', async () => {
    const writeText = vi.fn(() => Promise.resolve());
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    draw();
    expect(await screen.findByText(CODE)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Copia' }));
    await waitFor(() => {
      expect(writeText).toHaveBeenCalledWith(CODE);
    });
  });

  it('is sent as pasted, and then names whom it was made for', async () => {
    const { invalidated } = draw();
    const box = await screen.findByRole('textbox', { name: 'Incolla la licenza o scegli il file' });
    const use = screen.getByRole('button', { name: 'Usa questa licenza' });
    expect(use).toBeDisabled();
    fireEvent.change(box, { target: { value: '> -----BEGIN AURA LICENCE-----' } });
    page.customer = 'Officina Prova';
    fireEvent.click(use);
    expect(await screen.findByText('Officina Prova')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('La licenza è attiva.');
    expect(puts).toEqual([['/api/admin/licence', { licence: '> -----BEGIN AURA LICENCE-----' }]]);
    expect(screen.getByRole('textbox')).toHaveValue('');
    expect(invalidated).toHaveBeenCalledWith({ queryKey: ['me'] });
  });

  it('reads the file', async () => {
    draw();
    const input = await screen.findByTestId('licence-file');
    fireEvent.change(input, { target: { files: [new File(['the file'], 'licenza.txt')] } });
    await waitFor(() => {
      expect(screen.getByRole('textbox')).toHaveValue('the file');
    });
  });

  it.each([
    ['licence_malformed', 422, /non è intera/],
    ['licence_several', 422, /più di una licenza/],
    ['licence_signature', 422, /non è valida/],
    ['licence_other_installation', 422, /un'altra installazione/],
    ['licence_expired', 422, /già scaduta/],
    ['licence_older', 422, /più vecchia/],
    ['modules_unavailable', 502, /Riprova/],
  ])('refused with %s says why and keeps the text', async (error, status, sentence) => {
    refuse = new Response(JSON.stringify({ error }), { status });
    draw();
    const box = await screen.findByRole('textbox');
    fireEvent.change(box, { target: { value: 'pasted' } });
    fireEvent.click(screen.getByRole('button', { name: 'Usa questa licenza' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(sentence);
    expect(box).toHaveValue('pasted');
    expect(box).toHaveAccessibleDescription(sentence);
    fireEvent.change(box, { target: { value: 'pasted again' } });
    await waitFor(() => {
      expect(screen.queryByRole('alert')).toBeNull();
    });
  });
});

it('says when the modules cannot be read', async () => {
  read = 502;
  draw();
  expect(await screen.findByRole('alert')).toHaveTextContent('Non riesco a leggere i moduli');
});
