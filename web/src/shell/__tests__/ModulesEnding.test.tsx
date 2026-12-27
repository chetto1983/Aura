import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../../i18n/i18n';
import { createQueryClient } from '../../queryClient';
import type { ModuleStatus } from '../../settings/modulesApi';
import { ModulesEnding } from '../ModulesEnding';

const DAY_MS = 24 * 60 * 60 * 1000;
const NOW = new Date(2027, 0, 20, 9).getTime();
const inDays = (days: number) => new Date(NOW + days * DAY_MS).toISOString();

let capabilities: string[];
let asked: string[];
let module: ModuleStatus;
let others: ModuleStatus[];

beforeEach(async () => {
  await i18n.changeLanguage('it');
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
  capabilities = ['agent.run', 'identity.create'];
  asked = [];
  others = [];
  module = {
    name: 'crm',
    on: true,
    allowed: true,
    reason: 'trial',
    until: inDays(6),
    state: 'running',
  };
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      asked.push(url);
      const body =
        url === '/api/me'
          ? { identity_id: 'me', capabilities, modules: ['crm'] }
          : { installation: 'code', customer: '', modules: [module, ...others] };
      return Promise.resolve(new Response(JSON.stringify(body)));
    }),
  );
});

afterEach(async () => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

function draw() {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <MemoryRouter>
        <ModulesEnding />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

it.each([
  ['trial', 'CRM: la prova finisce il 25 gennaio 2027. Per tenerlo serve una licenza.'],
  ['licensed', 'CRM: la licenza vale fino al 25 gennaio 2027.'],
  ['grace', 'CRM: la licenza è scaduta. Dopo il 25 gennaio 2027 si spegne'],
] as const)(
  'says in the last week that the %s ends, and leads to the page',
  async (reason, text) => {
    module = { ...module, reason };
    draw();
    expect(await screen.findByRole('status')).toHaveTextContent(text);
    expect(screen.getByRole('link', { name: 'Apri Moduli' })).toHaveAttribute(
      'href',
      '/?settings=modules',
    );
  },
);

const forever = { reason: 'licensed', until: undefined } as const;
it.each([
  ['earlier than the last week', { until: inDays(7) }],
  ['for a module that is off', { on: false }],
  ['for a licence without an end', forever],
  ['for a module that is not installed here', { state: 'missing' }],
])('says nothing %s', async (_when, change) => {
  others = [{ ...module, reason: 'grace' }];
  module = { ...module, ...change } as ModuleStatus;
  draw();
  // The other module's sentence is there, and alone.
  expect(await screen.findByRole('status')).toHaveTextContent(
    /^CRM: la licenza è scaduta\. [^:]+ Apri Moduli$/,
  );
});

it('asks and says nothing to a member', async () => {
  capabilities = ['agent.run'];
  draw();
  await waitFor(() => {
    expect(asked).toEqual(['/api/me']);
  });
  expect(screen.queryByRole('status')).toBeNull();
});
