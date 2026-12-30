import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { vi } from 'vitest';
import CRMWorkspace from '../crm/CRMWorkspace';
import i18n from '@/i18n/i18n';

// A fake of /api/crm at the fetch boundary, so the CRM surface's tests run through the real API
// module, hooks and error handling: the records a seeded workspace gives, every write recorded.

const STAGES = [
  { id: 'pro', label: 'Prospezione' },
  { id: 'neg', label: 'Negoziazione/Revisione' },
];

const PEOPLE = [
  {
    id: 'p-1',
    attributes: {
      name: 'Marco Ferraris',
      company_id: 'c-1',
      created_at: '2026-12-05T14:26:22.000000Z',
      updated_at: '2026-12-05T14:26:22.000000Z',
      custom_fields: {
        job_title: 'Amministratore delegato',
        emails: [{ id: 'm@f.it', label: 'm@f.it' }],
      },
    },
    company: { id: 'c-1', name: 'Officine Meccaniche Ferraris' },
  },
];

const COMPANY = {
  id: 'c-1',
  attributes: {
    name: 'Officine Meccaniche Ferraris',
    created_at: '2026-12-05T14:26:08.000000Z',
    updated_at: '2026-12-05T14:26:08.000000Z',
    custom_fields: { domains: [{ id: 'ferraris-om.it', label: 'ferraris-om.it' }], icp: true },
    people_count: 1,
  },
  people: [{ id: 'p-1', name: 'Marco Ferraris' }],
  creator: { id: 'u-1', name: 'operator@aura.test' },
};

const OTHER_COMPANY = {
  id: 'c-2',
  attributes: { ...COMPANY.attributes, name: 'Cantine Dal Molin', custom_fields: {} },
};

const DEALS = [
  {
    id: 'd-1',
    attributes: {
      name: 'Linea di saldatura robotizzata',
      created_at: '2026-12-05T14:26:36.000000Z',
      updated_at: '2026-12-05T14:26:36.000000Z',
      custom_fields: {
        amount: 185000,
        close_date: '2026-12-22T00:00:00.000000Z',
        stage: STAGES[1],
      },
    },
    company: { id: 'c-1', name: 'Officine Meccaniche Ferraris' },
    contact: { id: 'p-1', name: 'Marco Ferraris' },
  },
];

const NOTE = {
  id: 'n-1',
  attributes: {
    title: 'Chiamata con Marco',
    created_at: '2026-12-05T20:09:53.000000Z',
    updated_at: '2026-12-05T20:09:53.000000Z',
    custom_fields: { body: '<p>Vuole il preventivo</p>' },
  },
  creator: { id: 'u-2', name: 'carla@aura.test' },
};

const TASK = {
  id: 't-1',
  attributes: {
    title: 'Richiamare Marco',
    created_at: '2026-12-05T20:09:53.000000Z',
    updated_at: '2026-12-05T20:09:53.000000Z',
    custom_fields: {
      description: null,
      due_date: '2026-12-11T00:00:00.000000Z',
      priority: { id: 'high', label: 'Alta' },
      status: { id: 'todo', label: 'Da fare' },
    },
  },
};

const SCHEMAS: Record<string, unknown> = {
  notes: { custom_fields: { body: { name: 'Testo', type: 'rich-editor' } } },
  tasks: {
    custom_fields: {
      due_date: { name: 'Scadenza', type: 'date-time' },
      status: {
        name: 'Stato',
        type: 'select',
        options: [
          { id: 'todo', label: 'Da fare' },
          { id: 'done', label: 'Completata' },
        ],
      },
    },
  },
  people: {
    custom_fields: {
      job_title: { name: 'Qualifica', type: 'text' },
      emails: { name: 'Email', type: 'email' },
    },
  },
  companies: {
    custom_fields: {
      domains: { name: 'Domini', type: 'domain' },
      icp: { name: 'ICP', type: 'toggle' },
    },
  },
  opportunities: {
    custom_fields: {
      amount: { name: 'Importo', type: 'currency' },
      close_date: { name: 'Data di chiusura', type: 'date' },
      stage: { name: 'Fase', type: 'select', options: STAGES },
    },
  },
};

/** Carla's open tasks, as `assigned_to_me` answers them, sorted by due date. */
const MINE = [
  {
    id: 't-2',
    attributes: {
      title: 'Mandare il preventivo',
      custom_fields: { due_date: '2026-12-01T00:00:00.000000Z' },
    },
  },
  {
    id: 't-4',
    attributes: {
      title: 'Confermare la consegna',
      custom_fields: { due_date: '2026-12-07T00:00:00.000000Z' },
    },
  },
  TASK,
  { id: 't-3', attributes: { title: 'Aggiornare il listino', custom_fields: { due_date: null } } },
];

/** The summary tool's answer, its shape as measured on 2026-12-06: a stage without deals is left
 * out, and one the stage settings do not name may appear. */
const SUMMARY = {
  as_of: { date: '2026-12-06', timezone: 'Europe/Rome' },
  companies: { total: 6 },
  people: { total: 9 },
  notes: { total: 2 },
  opportunities: {
    total: 5,
    by_stage: {
      'Negoziazione/Revisione': { count: 4, total_amount: 500000 },
      'Fase rinominata': { count: 1, total_amount: 1000 },
    },
    total_pipeline_value: 501000,
    truncated: false,
  },
  tasks: { total: 7, overdue: 3, due_this_week: 2 },
};

const ACCOUNT = {
  user: { id: 'u-me', name: 'carla@aura.test', timezone: 'Europe/Rome' },
  members: [
    { id: 'u-me', name: 'carla@aura.test' },
    { id: 'u-2', name: 'bruno@aura.test' },
  ],
};

function page(items: readonly unknown[]) {
  return { items, page: 1, per_page: 25, total: items.length, has_more: false };
}

interface StagedDeal {
  readonly attributes: {
    readonly custom_fields: { readonly stage?: { readonly id: string } | undefined };
  };
}

/** The deals a list call asks for, as Relaticle pages them: a stage filter by option id
 * (`$eq` or `$in`) or `$is_empty`, 25 a page. */
function dealPage(url: string, deals: readonly StagedDeal[]) {
  const params = new URL(url, 'http://x').searchParams;
  const filter = JSON.parse(params.get('filter') ?? '{}') as {
    custom_fields?: { stage?: { $eq?: string; $in?: readonly string[]; $is_empty?: boolean } };
  };
  const stage = filter.custom_fields?.stage;
  const matching = deals.filter((deal) => {
    const held = deal.attributes.custom_fields.stage?.id;
    if (stage === undefined) return true;
    if (stage.$is_empty === true) return held === undefined;
    return stage.$in !== undefined ? stage.$in.includes(held ?? '') : held === stage.$eq;
  });
  const at = Number(params.get('page') ?? '1');
  return {
    items: matching.slice((at - 1) * 25, at * 25),
    page: at,
    per_page: 25,
    total: matching.length,
    has_more: at * 25 < matching.length,
  };
}

/** Marco Ferraris's history: the agent's change, then Laura's own, then (page 2) his creation. */
const HISTORY: Readonly<Record<string, unknown>> = {
  '1': {
    items: [
      {
        at: '2026-12-06T10:30:00+00:00',
        by: 'Laura Bianchi',
        event: 'custom_field_changes',
        changes: [{ field: 'Telefono', old: '011 555 0101', new: '011 555 0199' }],
        aura: { run: 'turn-1', actor: 'parent' },
      },
      {
        at: '2026-12-06T09:00:00+00:00',
        by: 'Laura Bianchi',
        event: 'updated',
        changes: [{ field: 'Name', old: 'Marco Ferrari', new: 'Marco Ferraris' }],
        aura: null,
      },
    ],
    next_page: 2,
  },
  '2': {
    items: [
      {
        at: '2026-12-01T08:00:00+00:00',
        by: 'Laura Bianchi',
        event: 'created',
        changes: [{ field: 'Name', old: null, new: 'Marco Ferrari' }],
        aura: null,
      },
    ],
    next_page: null,
  },
};

interface Sent {
  readonly method: string;
  readonly url: string;
  readonly body: unknown;
}

export function stubCRM(
  opts: {
    readonly listStatus?: number;
    readonly writeStatus?: number;
    readonly notes?: readonly unknown[];
    readonly deals?: readonly StagedDeal[];
    /** A stage whose pages past the first fail once. */
    readonly failStage?: string;
    /** The deals without a stage fail their first read once; later reads wait for it to settle. */
    readonly failNoStage?: Promise<void>;
    /** The schemas answer only once this settles. */
    readonly holdSchema?: Promise<void>;
    /** The first read of the contacts' schema fails. */
    readonly failSchema?: boolean;
    /** The tasks `assigned_to_me` answers. */
    readonly mine?: readonly unknown[];
    /** When Marco Ferraris was added and last changed. */
    readonly personAt?: string;
  } = {},
) {
  const people = PEOPLE.map((person) =>
    opts.personAt === undefined
      ? person
      : {
          ...person,
          attributes: {
            ...person.attributes,
            created_at: opts.personAt,
            updated_at: opts.personAt,
          },
        },
  );
  const urls: string[] = [];
  const sent: Sent[] = [];
  let failures = opts.failStage === undefined ? 0 : 1;
  let noStageFailures = opts.failNoStage === undefined ? 0 : 1;
  let schemaFailures = opts.failSchema === true ? 1 : 0;
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      urls.push(url);
      const path = url.split('?')[0] ?? '';
      const json = (body: unknown, status = 200) =>
        Promise.resolve(new Response(JSON.stringify(body), { status }));
      const method = init?.method ?? 'GET';
      if (method !== 'GET') {
        sent.push({
          method,
          url,
          body: JSON.parse(typeof init?.body === 'string' ? init.body : 'null') as unknown,
        });
        if (opts.writeStatus !== undefined)
          return json(
            { error: 'crm_refused', message: 'Il campo nome è obbligatorio.' },
            opts.writeStatus,
          );
        return json({ data: method === 'POST' ? { ...people[0], id: 'p-new' } : people[0] });
      }
      const schema = /\/api\/crm\/schema\/(\w+)$/.exec(path);
      if (path === '/api/crm/schema/people' && schemaFailures > 0) {
        schemaFailures -= 1;
        return json({ error: 'crm_unreachable' }, 502);
      }
      if (schema)
        return (opts.holdSchema ?? Promise.resolve()).then(() => json(SCHEMAS[schema[1] ?? '']));
      if (path === '/api/crm/people/p-1' || path === '/api/crm/people/p-new')
        return json({ data: people[0] });
      if (path === '/api/crm/history/people/p-1')
        return json(HISTORY[new URL(url, 'http://x').searchParams.get('page') ?? '']);
      if (path === '/api/crm/companies/c-1') return json({ data: COMPANY });
      if (path === '/api/crm/companies/c-2')
        return json({ data: { ...OTHER_COMPANY, people: [] } });
      if (path === '/api/crm/opportunities/d-1') return json({ data: DEALS[0] });
      if (path === '/api/crm/settings/stages')
        return json({
          data: {
            colors: true,
            options: [
              {
                id: 'pro',
                name: 'Prospezione',
                color: '#05d17e',
                description: 'Ricerca di un nuovo cliente.',
                records: 1,
              },
              {
                id: 'neg',
                name: 'Negoziazione/Revisione',
                color: null,
                description: null,
                records: 1,
              },
            ],
          },
        });
      if (path === '/api/crm/search') {
        const q = new URL(url, 'http://x').searchParams.get('q') ?? '';
        if (q === 'Nessuno') return json({ results: [], truncated: false });
        return json({
          results: [
            {
              entity: 'people',
              id: 'p-1',
              title: 'Marco Ferraris',
              subtitle: 'Officine Meccaniche Ferraris',
            },
            { entity: 'opportunities', id: 'd-1', title: DEALS[0]?.attributes.name },
            { entity: 'tasks', id: 't-1', title: 'Richiamare Marco' },
            { entity: 'notes', id: 'n-1', title: 'Chiamata con Marco' },
          ],
          truncated: true,
        });
      }
      if (path === '/api/crm/account') return json(ACCOUNT);
      if (path === '/api/crm/summary') return json(SUMMARY);
      if (path === '/api/crm/tasks/t-1')
        return json({
          data: {
            ...TASK,
            people: [{ id: 'p-1', name: 'Marco Ferraris' }],
            assignees: [{ id: 'u-2', name: 'bruno@aura.test' }],
          },
        });
      if (path === '/api/crm/notes/n-1') return json({ data: NOTE });
      if (path === '/api/crm/pipeline')
        return json({
          rows: [{ label: 'Negoziazione/Revisione', count: 4, total_amount: 500000 }],
        });
      if (opts.listStatus !== undefined) return json({ error: 'crm_unavailable' }, opts.listStatus);
      if (path === '/api/crm/people') return json(page(url.includes('q=Nessuno') ? [] : people));
      if (path === '/api/crm/opportunities') {
        const later = new URL(url, 'http://x').searchParams.get('page') !== null;
        if (
          failures > 0 &&
          later &&
          url.includes(encodeURIComponent(`"${opts.failStage ?? ''}"`))
        ) {
          failures -= 1;
          return json({ error: 'crm_unreachable' }, 502);
        }
        if (opts.failNoStage !== undefined && url.includes('is_empty')) {
          if (noStageFailures > 0) {
            noStageFailures -= 1;
            return json({ error: 'crm_unreachable' }, 502);
          }
          return opts.failNoStage.then(() => json(dealPage(url, opts.deals ?? DEALS)));
        }
        return json(dealPage(url, opts.deals ?? DEALS));
      }
      if (path === '/api/crm/companies') return json(page([COMPANY, OTHER_COMPANY]));
      if (path === '/api/crm/notes') return json(page(opts.notes ?? [NOTE]));
      if (path === '/api/crm/tasks')
        return json(page(url.includes('assigned_to_me') ? (opts.mine ?? MINE) : [TASK]));
      return json(page([]));
    }),
  );
  return { urls, sent };
}

/** The CRM on the contacts' list, where most tests start; `landing` leaves it where it opens. */
export function renderCRM({ landing = false }: { readonly landing?: boolean } = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(
    <QueryClientProvider client={client}>
      <CRMWorkspace />
    </QueryClientProvider>,
  );
  if (!landing) fireEvent.click(screen.getByRole('button', { name: i18n.t('crm.tabs.people') }));
  return view;
}
