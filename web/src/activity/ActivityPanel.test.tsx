import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../i18n/i18n';
import type { ApprovalGrant } from '../approvals/useApprovalGrants';
import type { SchedulerTask } from '../governance/governanceApi';
import { ActivityPanel } from './ActivityPanel';
import type { ActivityRow, ActivitySnapshot } from './activityApi';

const mocks = vi.hoisted(() => ({
  isAdmin: true,
  requestGovernanceSection: vi.fn(),
}));

vi.mock('../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: mocks.isAdmin }),
}));
vi.mock('../governance/sectionRequest', () => ({
  requestGovernanceSection: mocks.requestGovernanceSection,
}));

const TASK: SchedulerTask = {
  ID: 't1',
  Kind: 'reminder',
  ScheduleKind: 'cron',
  CronExpr: '30 9 * * *',
  EveryMinutes: 0,
  RunAt: '0001-01-01T00:00:00Z',
  TZ: 'Europe/Rome',
  StepBudget: 0,
  Status: 'active',
  NextRunAt: '2026-12-21T08:30:00Z',
  NotifyRoute: 'stdout',
  CreatedAt: '2026-12-01T00:00:00Z',
  UpdatedAt: '2026-12-01T00:00:00Z',
  Payload: { title: 'Pillola' },
  ConsecutiveFailures: 0,
};

const TODAY_ROWS: readonly ActivityRow[] = [
  {
    at: '2026-12-20T08:00:00Z',
    kind: 'run',
    id: 'run-1',
    taskId: 't1',
    taskKind: 'agent_job',
    taskPayload: { title: 'Rassegna' },
    status: 'completed',
    summary: 'Tre notizie',
    attempts: 1,
    conversationId: 'conv-1',
  },
  {
    at: '2026-12-20T07:00:00Z',
    kind: 'run',
    id: 'run-2',
    taskId: 't2',
    taskKind: 'agent_job',
    taskPayload: { title: 'Senza chat' },
    status: 'completed',
    summary: 'Fatto',
    attempts: 1,
  },
];

function snapshot(over: Partial<ActivitySnapshot> = {}, omitted = 0): ActivitySnapshot {
  return {
    timeZone: 'Europe/Rome',
    upcoming: [TASK],
    days: [
      { date: '2026-12-20', rows: TODAY_ROWS, omitted },
      { date: '2026-12-19', rows: [], omitted: 0 },
    ],
    ...over,
  };
}

const GRANT: ApprovalGrant = {
  tool: 'mail_send',
  action: 'send',
  subject: 'invio a me@example.com',
  granted_at: '2026-12-20T08:00:00Z',
};

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function urlOf(input: RequestInfo | URL): string {
  return typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
}

/** Answers the panel's three endpoints; revoke answers with revokeStatus once `revoked` settles. */
function serve(
  body: ActivitySnapshot,
  {
    grants = [],
    revokeStatus = 200,
    revoked = Promise.resolve(),
  }: { grants?: ApprovalGrant[]; revokeStatus?: number; revoked?: Promise<void> } = {},
) {
  const fetchMock = vi.fn((input: RequestInfo | URL, _init?: RequestInit) => {
    const url = urlOf(input);
    if (url.endsWith('/api/approvals/grants/revoke')) {
      return revoked.then(() => json({ revoked: true }, revokeStatus));
    }
    if (url.endsWith('/api/approvals/grants')) return Promise.resolve(json(grants));
    return Promise.resolve(json(body));
  });
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

function revokeCalls(fetchMock: ReturnType<typeof serve>) {
  return fetchMock.mock.calls.filter(([input]) => urlOf(input).endsWith('/grants/revoke'));
}

function renderPanel(
  onOpenBoard = vi.fn(),
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } }),
) {
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ActivityPanel onClose={vi.fn()} onOpenBoard={onOpenBoard} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return onOpenBoard;
}

beforeEach(async () => {
  mocks.isAdmin = true;
  mocks.requestGovernanceSection.mockClear();
  await i18n.changeLanguage('it');
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('ActivityPanel', () => {
  it('shows the next tasks and the two days', async () => {
    serve(snapshot());
    renderPanel();
    expect(await screen.findByRole('heading', { name: 'Prossime' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Oggi' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Ieri' })).toBeInTheDocument();
    expect(screen.getByText('Pillola')).toBeInTheDocument();
    expect(screen.getByText('Tre notizie')).toBeInTheDocument();
  });

  it('says Niente for an empty day, and how many a capped day leaves out', async () => {
    serve(snapshot({}, 3));
    renderPanel();
    expect(await screen.findByText('Niente')).toBeInTheDocument();
    expect(screen.getByText('Altre 3')).toBeInTheDocument();
  });

  it('labels a task awaiting its approval with the board label', async () => {
    serve(snapshot({ upcoming: [{ ...TASK, Status: 'pending_approval' }] }));
    renderPanel();
    expect(await screen.findByText('In attesa di approvazione')).toBeInTheDocument();
  });

  it('links a run to its chat, and leaves one without a chat as plain text', async () => {
    serve(snapshot());
    renderPanel();
    expect(await screen.findByRole('link', { name: 'Rassegna' })).toHaveAttribute(
      'href',
      '/c/conv-1',
    );
    expect(screen.getByText('Senza chat')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Senza chat' })).toBeNull();
  });

  it('opens the scheduler board from "Vedi tutte le attività"', async () => {
    serve(snapshot());
    const onOpenBoard = renderPanel();
    fireEvent.click(await screen.findByRole('button', { name: 'Vedi tutte le attività' }));
    expect(mocks.requestGovernanceSection).toHaveBeenCalledWith('scheduler');
    expect(onOpenBoard).toHaveBeenCalledOnce();
  });

  it('offers no link to the board to someone who cannot open it', async () => {
    mocks.isAdmin = false;
    serve(snapshot());
    renderPanel();
    await screen.findByRole('heading', { name: 'Prossime' });
    expect(screen.queryByRole('button', { name: 'Vedi tutte le attività' })).toBeNull();
  });

  it('says so when the activity cannot be read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('boom', { status: 502 }))),
    );
    renderPanel();
    expect(await screen.findByRole('alert')).toHaveTextContent('Impossibile caricare le attività.');
  });

  it('keeps the activity it has when a refresh fails', async () => {
    serve(snapshot());
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderPanel(vi.fn(), client);
    await screen.findByText('Tre notizie');
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('boom', { status: 502 }))),
    );
    await client.refetchQueries({ queryKey: ['activity'] });
    expect(client.getQueryState(['activity'])?.status).toBe('error');
    // React Query notifies its observers on the next macrotask: let the panel see the failure.
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
    expect(screen.getByText('Tre notizie')).toBeInTheDocument();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('shows a decided approval with its words, linked to its chat', async () => {
    const approval: ActivityRow = {
      at: '2026-12-20T09:00:00Z',
      kind: 'approval',
      id: 'ap-1',
      status: 'done',
      scope: 'always',
      brief: 'invio mail',
      toolName: 'mail_send',
      conversationId: 'conv-9',
    };
    serve(snapshot({ days: [{ date: '2026-12-20', rows: [approval], omitted: 0 }] }));
    renderPanel();
    expect(await screen.findByRole('link', { name: 'Approvata: invio mail' })).toHaveAttribute(
      'href',
      '/c/conv-9',
    );
    expect(screen.getByText('sempre')).toBeInTheDocument();
  });

  it('lists the active grants as tool · action · subject', async () => {
    serve(snapshot(), { grants: [GRANT] });
    renderPanel();
    expect(
      await screen.findByRole('heading', { name: 'Autorizzazioni attive' }),
    ).toBeInTheDocument();
    expect(screen.getByText('mail_send · send · invio a me@example.com')).toBeInTheDocument();
  });

  it('leaves the grants section out when there are none', async () => {
    serve(snapshot());
    renderPanel();
    await screen.findByText('Tre notizie');
    expect(screen.queryByRole('heading', { name: 'Autorizzazioni attive' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Revoca' })).toBeNull();
  });

  it('revokes a grant by its tool and action, once however fast it is clicked again', async () => {
    let release: (() => void) | undefined;
    const revoked = new Promise<void>((resolve) => {
      release = resolve;
    });
    const fetchMock = serve(snapshot(), { grants: [GRANT], revoked });
    const grantReads = () =>
      fetchMock.mock.calls.filter(([input]) => urlOf(input).endsWith('/api/approvals/grants'))
        .length;
    renderPanel();
    const revoke = await screen.findByRole('button', { name: 'Revoca' });
    fireEvent.click(revoke);
    await waitFor(() => {
      expect(revoke).toBeDisabled();
    });
    fireEvent.click(revoke);
    const [, init] = revokeCalls(fetchMock)[0] ?? [];
    expect(revokeCalls(fetchMock)).toHaveLength(1);
    expect(init?.method).toBe('POST');
    expect(JSON.parse(init?.body as string)).toEqual({ tool: 'mail_send', action: 'send' });
    const readsBefore = grantReads();
    release?.();
    await waitFor(() => {
      expect(grantReads()).toBeGreaterThan(readsBefore);
    });
  });

  it('keeps the grant and says so when the revoke fails', async () => {
    serve(snapshot(), { grants: [GRANT], revokeStatus: 500 });
    renderPanel();
    fireEvent.click(await screen.findByRole('button', { name: 'Revoca' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Non sono riuscito a revocare questa approvazione. Non è cambiato niente.',
    );
    expect(screen.getByText('mail_send · send · invio a me@example.com')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Revoca' })).toBeEnabled();
  });
});
