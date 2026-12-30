import type { Page } from '@playwright/test';

// The conversation and the /api/governance/* answers Strumenti's specs draw over the served SPA.

export const CONV_ID = '99999999-9999-9999-9999-999999999999';
const TASK_ID = '11111111-1111-1111-1111-111111111111';

const MCP_SERVERS = {
  servers: [
    {
      name: 'github',
      trust: 'trusted',
      runtime: 'stdio',
      startupState: 'configured',
      authStatus: 'ok',
      envKeys: [{ key: 'GITHUB_TOKEN', redacted: true }],
      removable: true,
    },
    {
      name: 'filesystem',
      trust: 'trusted',
      runtime: 'stdio',
      startupState: 'configured',
      authStatus: 'ok',
      envKeys: [],
      removable: false,
    },
    // A catalogue connector with its words, and a server with a name that cannot be broken.
    {
      name: 'mail',
      trust: 'trusted_recipe',
      runtime: 'local',
      startupState: 'ready',
      authStatus: 'ok',
      envKeys: [],
      removable: false,
      title: { it: 'Posta, calendario e contatti', en: 'Mail, calendar and contacts' },
      about: { it: 'La posta.', en: 'Aura reads and writes your mail.' },
      icon: 'mail',
    },
    {
      name: 'wordcraft',
      trust: 'trusted_recipe',
      runtime: 'box',
      startupState: 'ready',
      authStatus: 'ok',
      envKeys: [],
      removable: false,
      title: { it: 'Documenti Word', en: 'Word documents' },
      about: { it: 'Aura scrive documenti.', en: 'Aura writes documents.' },
      icon: 'file-pen',
    },
    {
      name: 'averyveryverylongregisteredservernamewithnobreakatall_and_more_of_it_still',
      trust: 'blocked',
      runtime: 'stdio',
      startupState: 'disabled',
      authStatus: 'ok',
      envKeys: [],
      removable: true,
    },
  ],
};

/** Each connector's look: its state, and what the probe said when it was dialled. */
const LOOKS: Record<string, object> = {
  github: { state: 'ready', ok: true, tool_count: 4, detail: 'ok (4 tools)' },
  filesystem: {
    state: 'error',
    ok: false,
    tool_count: 0,
    detail: 'dial failed',
    err: 'connection refused',
  },
  mail: { state: 'asleep', ok: false, tool_count: 0, detail: '' },
  wordcraft: { state: 'asleep', ok: false, tool_count: 0, detail: '' },
};

const SKILLS_ACTIVE = {
  skills: [{ name: 'golang-testing', description: 'Go test patterns', type: 'instruction' }],
};

const CONNECTOR_TOOLS = {
  tools: [
    {
      tool: 'github__delete_repository_and_everything_in_it',
      name: 'delete_repository_and_everything_in_it',
      title: '',
      answer: 'asks',
    },
    { tool: 'github__list_issues', name: 'list_issues', title: 'List issues', answer: 'runs' },
    { tool: 'github__read_file', name: 'read_file', title: 'Read a file', answer: 'runs' },
    {
      tool: 'github__merge_pull_request',
      name: 'merge_pull_request',
      title: 'Merge a pull request',
      answer: 'forbidden',
    },
  ],
};

const SCHED_TASKS = {
  tasks: [
    {
      ID: TASK_ID,
      Kind: 'reminder',
      ScheduleKind: 'cron',
      CronExpr: '0 9 * * *',
      EveryMinutes: 0,
      RunAt: '0001-01-01T00:00:00Z',
      TZ: 'UTC',
      StepBudget: 10,
      Status: 'active',
      NextRunAt: '2026-06-21T09:00:00Z',
      NotifyRoute: 'telegram',
      IdentityID: 'local',
      OriginConversationID: '',
      CreatedAt: '2026-06-01T09:00:00Z',
      UpdatedAt: '2026-06-01T09:00:00Z',
    },
  ],
};

const SCHED_RUNS = {
  runs: [
    {
      ID: 'run-1',
      TaskID: TASK_ID,
      Status: 'completed',
      StepBudget: 10,
      StartedAt: '2026-06-19T09:00:00Z',
      LastHeartbeatAt: '2026-06-19T09:01:00Z',
      CompletedWithHash: 'h',
      Summary: 'first run',
      LastError: '',
      MissedSince: '0001-01-01T00:00:00Z',
      PausedStateToken: '',
      CompletedAt: '2026-06-19T09:02:00Z',
    },
  ],
};

export function json(body: unknown) {
  return { status: 200, contentType: 'application/json', body: JSON.stringify(body) };
}

async function installGovernanceRoutes(page: Page) {
  await page.route('**/api/conversations*', (route) => {
    if (route.request().url().includes(`/api/conversations/${CONV_ID}`)) {
      return route.fulfill(
        json({
          id: CONV_ID,
          title: 'Gov thread',
          status: 'active',
          total_input_tokens: 0,
          total_output_tokens: 0,
          total_cached_tokens: 0,
          total_cost_usd: 0,
        }),
      );
    }
    return route.fulfill({ status: 200, contentType: 'application/json', body: '[]' });
  });
  await page.route('**/api/conversations/*/rot-events', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: '[]' }),
  );
  await page.route('**/api/approvals', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: '[]' }),
  );
  await page.route('**/threads/*/messages*', (route) =>
    route.fulfill(json({ type: 'MESSAGES_SNAPSHOT', messages: [] })),
  );

  await page.route('**/api/governance/mcp', (route) => route.fulfill(json(MCP_SERVERS)));
  await page.route('**/api/governance/mcp/*/probe', (route) => {
    const name = route.request().url().split('/').at(-2) ?? '';
    const look = LOOKS[name] ?? { state: 'off', ok: false, tool_count: 0, detail: '' };
    return route.fulfill(json({ name, ...look }));
  });
  // No connector here has an account of its own to link.
  await page.route('**/api/governance/mcp/*/authorization', (route) =>
    route.fulfill(json({ supported: false, authorized: false })),
  );
  await page.route('**/api/governance/mcp/*/tools', (route) =>
    route.fulfill(json(CONNECTOR_TOOLS)),
  );
  await page.route('**/api/governance/skills?*', (route) => route.fulfill(json(SKILLS_ACTIVE)));
  await page.route('**/api/governance/skills/audit*', (route) => route.fulfill(json({ rows: [] })));
  await page.route('**/api/governance/scheduler', (route) => route.fulfill(json(SCHED_TASKS)));
  await page.route('**/api/governance/scheduler/*/runs*', (route) =>
    route.fulfill(json(SCHED_RUNS)),
  );
}

export async function installPageRoutes(page: Page) {
  await installGovernanceRoutes(page);
  await page.route('**/api/governance/plugins', (route) => route.fulfill(json({ plugins: [] })));
  await page.route('**/api/admin/identities', (route) =>
    route.fulfill(json({ identities: [{ id: TASK_ID, name: 'Ada' }] })),
  );
  await page.route('**/api/admin/audit?*', (route) => route.fulfill(json({ events: [] })));
}
