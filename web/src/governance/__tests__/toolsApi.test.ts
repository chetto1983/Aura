import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  cancelSchedulerTask,
  editSchedulerTask,
  fetchSchedulerRuns,
  fetchSchedulerTasks,
  pauseSchedulerTask,
  resumeSchedulerTask,
  runSchedulerTask,
} from '../schedulerApi';
import {
  fetchConnectorTools,
  fetchMcpServers,
  probeMcpServer,
  whatsappConnectLogout,
  whatsappConnectStatus,
} from '../mcpApi';
import { fetchSkills, fetchSkillsAudit } from '../skillsApi';
import { postJSON } from '../../api/json';

// the Tools data layer test — the data layer over the six Plan-02 reads. It asserts the same-origin
// throwing-fetch contract (a non-200, INCLUDING 401, THROWS Error("HTTP <n>") so the boards route
// the auth/error state), the credentials: 'same-origin' belt, the URL each fetcher hits, and the
// safe-empty unwrapping ({servers}/{skills}/{rows}/{tasks}/{runs} → [] when absent).

function okJSON(body: unknown) {
  return vi.fn(() => Promise.resolve(new Response(JSON.stringify(body), { status: 200 })));
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('the Tools data layer same-origin throwing fetch', () => {
  it('fetchMcpServers unwraps {servers} and sends Accept + same-origin', async () => {
    const fetchMock = okJSON({
      servers: [
        {
          name: 'github',
          source: 'recipe:github',
          trust: 'trusted',
          riskPolicy: 'trusted_recipe',
          runtime: 'stdio',
          startupState: 'configured',
          authStatus: 'ok',
          profiles: ['work'],
          envKeys: [{ key: 'GITHUB_TOKEN', redacted: true }],
          removable: true,
        },
      ],
    });
    vi.stubGlobal('fetch', fetchMock);

    const rows = await fetchMcpServers();
    expect(rows).toEqual([
      {
        name: 'github',
        source: 'recipe:github',
        trust: 'trusted',
        riskPolicy: 'trusted_recipe',
        runtime: 'stdio',
        startupState: 'configured',
        authStatus: 'ok',
        profiles: ['work'],
        envKeys: [{ key: 'GITHUB_TOKEN', redacted: true }],
        removable: true,
        title: { it: '', en: '' },
        about: { it: '', en: '' },
        icon: '',
      },
    ]);

    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe('/api/governance/mcp');
    expect(init.credentials).toBe('same-origin');
    expect((init.headers as Record<string, string>).Accept).toBe('application/json');
  });

  it('fetchMcpServers returns [] when the body omits servers', async () => {
    vi.stubGlobal('fetch', okJSON({}));
    expect(await fetchMcpServers()).toEqual([]);
  });

  it('fetchMcpServers normalizes null or missing arrays before UI render', async () => {
    vi.stubGlobal(
      'fetch',
      okJSON({
        servers: [
          {
            name: 'calendar',
            trust: 'trusted_recipe',
            runtime: 'remote_http',
            startupState: 'unknown',
            authStatus: 'unsupported',
            profiles: null,
            envKeys: null,
          },
          {
            name: 'whatsapp',
            trust: 'trusted_recipe',
            runtime: 'remote_http',
            startupState: 'unknown',
            authStatus: 'unsupported',
          },
        ],
      }),
    );

    expect(await fetchMcpServers()).toEqual([
      {
        name: 'calendar',
        source: '',
        trust: 'trusted_recipe',
        riskPolicy: '',
        runtime: 'remote_http',
        startupState: 'unknown',
        authStatus: 'unsupported',
        profiles: [],
        envKeys: [],
        removable: false,
        title: { it: '', en: '' },
        about: { it: '', en: '' },
        icon: '',
      },
      {
        name: 'whatsapp',
        source: '',
        trust: 'trusted_recipe',
        riskPolicy: '',
        runtime: 'remote_http',
        startupState: 'unknown',
        authStatus: 'unsupported',
        profiles: [],
        envKeys: [],
        removable: false,
        title: { it: '', en: '' },
        about: { it: '', en: '' },
        icon: '',
      },
    ]);
  });

  it('probeMcpServer encodes the name and hits the probe path', async () => {
    const fetchMock = okJSON({ name: 'a b', ok: true, tool_count: 1, detail: 'ok' });
    vi.stubGlobal('fetch', fetchMock);

    const res = await probeMcpServer('a b');
    expect(res.ok).toBe(true);
    const [url] = fetchMock.mock.calls[0] as unknown as [string];
    expect(url).toBe('/api/governance/mcp/a%20b/probe');
  });

  it('fetchConnectorTools encodes the name, and reads an answer it does not know as asking', async () => {
    const fetchMock = okJSON({
      tools: [
        { tool: 'a_b__read', name: 'read', title: 'Read', answer: 'runs' },
        { tool: 'a_b__wipe', name: 'wipe', title: null, answer: 'forbidden' },
        { name: 'send', answer: 'later' },
        { name: 'bare' },
      ],
    });
    vi.stubGlobal('fetch', fetchMock);

    expect(await fetchConnectorTools('a/b c')).toEqual([
      { tool: 'a_b__read', name: 'read', title: 'Read', answer: 'runs' },
      { tool: 'a_b__wipe', name: 'wipe', title: '', answer: 'forbidden' },
      { tool: '', name: 'send', title: '', answer: 'asks' },
      { tool: '', name: 'bare', title: '', answer: 'asks' },
    ]);
    const [url] = fetchMock.mock.calls[0] as unknown as [string];
    expect(url).toBe('/api/governance/mcp/a%2Fb%20c/tools');
  });

  // A body with no list is not a connector with no tools.
  it.each([{}, { tools: null }])('fetchConnectorTools refuses the body %j', async (body) => {
    vi.stubGlobal('fetch', okJSON(body));
    await expect(fetchConnectorTools('mail')).rejects.toThrow();
  });

  it('fetchSkills passes the stage and unwraps {skills}', async () => {
    const fetchMock = okJSON({ skills: [{ name: 's', description: '', type: 'instruction' }] });
    vi.stubGlobal('fetch', fetchMock);

    const rows = await fetchSkills('archived');
    expect(rows).toHaveLength(1);
    const [url] = fetchMock.mock.calls[0] as unknown as [string];
    expect(url).toBe('/api/governance/skills?stage=archived');
  });

  it('fetchSkillsAudit unwraps {rows}', async () => {
    vi.stubGlobal('fetch', okJSON({ rows: [{ ID: 'a' }] }));
    const rows = await fetchSkillsAudit();
    expect(rows).toHaveLength(1);
  });

  it('fetchSchedulerTasks unwraps {tasks}', async () => {
    vi.stubGlobal('fetch', okJSON({ tasks: [{ ID: 't' }] }));
    expect(await fetchSchedulerTasks()).toHaveLength(1);
  });

  it('fetchSchedulerRuns builds the limit/offset query and unwraps {runs}', async () => {
    const fetchMock = okJSON({ runs: [{ ID: 'r' }] });
    vi.stubGlobal('fetch', fetchMock);

    const rows = await fetchSchedulerRuns('task-1', 25, 50);
    expect(rows).toHaveLength(1);
    const [url] = fetchMock.mock.calls[0] as unknown as [string];
    expect(url).toBe('/api/governance/scheduler/task-1/runs?limit=25&offset=50');
  });

  it.each([
    ['run', 'POST', '/api/governance/scheduler/a%20b/run', () => runSchedulerTask('a b')],
    ['pause', 'POST', '/api/governance/scheduler/a%20b/pause', () => pauseSchedulerTask('a b')],
    ['resume', 'POST', '/api/governance/scheduler/a%20b/resume', () => resumeSchedulerTask('a b')],
    ['cancel', 'DELETE', '/api/governance/scheduler/a%20b', () => cancelSchedulerTask('a b')],
    [
      'edit',
      'PATCH',
      '/api/governance/scheduler/a%20b',
      () => editSchedulerTask('a b', { schedule_kind: 'every', every_minutes: 5 }),
    ],
  ] as const)('the %s verb sends %s to %s', async (_verb, method, path, call) => {
    const fetchMock = okJSON({});
    vi.stubGlobal('fetch', fetchMock);

    await call();
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe(path);
    expect(init.method).toBe(method);
  });

  it('returns [] when skills/audit/tasks/runs bodies omit their arrays', async () => {
    vi.stubGlobal('fetch', okJSON({}));
    expect(await fetchSkills('active')).toEqual([]);
    expect(await fetchSkillsAudit()).toEqual([]);
    expect(await fetchSchedulerTasks()).toEqual([]);
    expect(await fetchSchedulerRuns('t', 25, 0)).toEqual([]);
  });

  it('throws Error("HTTP 401") on a 401 so the board routes the auth state', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('', { status: 401 }))),
    );
    await expect(fetchMcpServers()).rejects.toThrow('HTTP 401');
  });

  it('throws Error("HTTP 503") on a 503 (service unavailable)', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('', { status: 503 }))),
    );
    await expect(probeMcpServer('x')).rejects.toThrow('HTTP 503');
  });

  it('throws Error("HTTP 404") on a probe for an unknown server', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('', { status: 404 }))),
    );
    await expect(probeMcpServer('ghost')).rejects.toThrow('HTTP 404');
  });

  it('whatsappConnectStatus normalizes the bridge status passthrough', async () => {
    const fetchMock = okJSON({
      state: 'connected',
      paired: true,
      jid: '123@s.whatsapp.net',
      connected: true,
      qr_available: false,
    });
    vi.stubGlobal('fetch', fetchMock);

    const status = await whatsappConnectStatus();
    expect(status).toEqual({
      state: 'connected',
      paired: true,
      jid: '123@s.whatsapp.net',
      connected: true,
      qrAvailable: false,
    });
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe('/api/connect/whatsapp/status');
    expect(init.credentials).toBe('same-origin');
  });

  it('whatsappConnectStatus coerces a partial/odd body to safe defaults', async () => {
    vi.stubGlobal('fetch', okJSON({ state: 'waiting_qr' }));
    expect(await whatsappConnectStatus()).toEqual({
      state: 'waiting_qr',
      paired: false,
      jid: '',
      connected: false,
      qrAvailable: false,
    });
  });

  it('whatsappConnectStatus throws Error("HTTP 503") when the bridge is unconfigured', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('', { status: 503 }))),
    );
    await expect(whatsappConnectStatus()).rejects.toThrow('HTTP 503');
  });

  it('whatsappConnectLogout POSTs the logout route', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(new Response(null, { status: 204 })));
    vi.stubGlobal('fetch', fetchMock);

    await whatsappConnectLogout();
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe('/api/connect/whatsapp/logout');
    expect(init.method).toBe('POST');
    expect(init.credentials).toBe('same-origin');
  });

  // A validation 400 carries the sidecar's own sentence. Throwing a bare "HTTP 400" discards the
  // one thing the operator needs (measured live 2026-08-22: an operator hit two of these and could
  // not see why), so the reason travels in the Error the boards render.
  it('surfaces the server reason on a non-2xx instead of a bare status', async () => {
    const reason =
      'Server name must contain only lowercase letters, digits, hyphens, and underscores.';
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify({ error: reason }), { status: 400 })),
      ),
    );
    await expect(postJSON('/api/governance/mcp', { name: 'Work' })).rejects.toThrow(reason);
  });

  it('falls back to the bare status when the error body carries no reason', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('<html>gateway</html>', { status: 502 }))),
    );
    await expect(postJSON('/api/governance/mcp', { name: 'work' })).rejects.toThrow('HTTP 502');
  });
});
