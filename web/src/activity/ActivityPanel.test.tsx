import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../i18n/i18n';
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

function serve(body: ActivitySnapshot) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify(body), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    ),
  );
}

function renderPanel(onOpenBoard = vi.fn()) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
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
});
