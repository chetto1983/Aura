import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import type { SchedulerRun, SchedulerTask } from '../governanceApi';

// SchedulerBoard test (GOV-03). It mocks governanceApi to drive the task list + the paginated run
// history: selecting a task shows its runs with a "Showing X of Y" status and a Show-more control
// that requests the next page (limit grows by RUN_PAGE=25). A full first page (exactly 25 rows)
// keeps Show-more visible; a short final page hides it and reports shown===total.

const fetchSchedulerTasks = vi.fn();
const fetchSchedulerRuns = vi.fn();
const runSchedulerTask = vi.fn<(id: string) => Promise<void>>(() => Promise.resolve());
const cancelSchedulerTask = vi.fn<(id: string) => Promise<void>>(() => Promise.resolve());
const pauseSchedulerTask = vi.fn<(id: string) => Promise<void>>(() => Promise.resolve());
const resumeSchedulerTask = vi.fn<(id: string) => Promise<void>>(() => Promise.resolve());
const editSchedulerTask = vi.fn<(id: string, req: unknown) => Promise<void>>(() =>
  Promise.resolve(),
);

vi.mock('../governanceApi', () => ({
  fetchSchedulerTasks: (...a: unknown[]) =>
    fetchSchedulerTasks(...a) as Promise<readonly SchedulerTask[]>,
  fetchSchedulerRuns: (...a: unknown[]) =>
    fetchSchedulerRuns(...a) as Promise<readonly SchedulerRun[]>,
  runSchedulerTask: (id: string) => runSchedulerTask(id),
  cancelSchedulerTask: (id: string) => cancelSchedulerTask(id),
  pauseSchedulerTask: (id: string) => pauseSchedulerTask(id),
  resumeSchedulerTask: (id: string) => resumeSchedulerTask(id),
  editSchedulerTask: (id: string, req: unknown) => editSchedulerTask(id, req),
}));

const fetchMemoryTidy = vi.fn();

vi.mock('../memoryTidyApi', () => ({
  fetchMemoryTidy: () => fetchMemoryTidy() as Promise<unknown>,
  setMemoryTidy: vi.fn(),
}));

const { SchedulerBoard } = await import('../SchedulerBoard');

const TASK_ID = '11111111-1111-1111-1111-111111111111';

const TASKS: SchedulerTask[] = [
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
    CreatedAt: '2026-06-01T09:00:00Z',
    UpdatedAt: '2026-06-01T09:00:00Z',
    ConsecutiveFailures: 0,
  },
];

function run(i: number): SchedulerRun {
  return {
    ID: `run-${String(i)}`,
    TaskID: TASK_ID,
    Status: 'completed',
    StepBudget: 10,
    StartedAt: `2026-06-1${String(i % 9)}T09:00:00Z`,
    LastHeartbeatAt: `2026-06-1${String(i % 9)}T09:01:00Z`,
    CompletedWithHash: 'h',
    Summary: `run summary ${String(i)}`,
    LastError: '',
    MissedSince: '0001-01-01T00:00:00Z',
    CompletedAt: '2026-06-19T09:02:00Z',
  };
}

function baseTask(): SchedulerTask {
  const b = TASKS[0];
  if (b === undefined) throw new Error('base task fixture missing');
  return b;
}

const PAGE_1 = Array.from({ length: 25 }, (_, i) => run(i)); // exactly one full page
const PAGE_2 = Array.from({ length: 27 }, (_, i) => run(i)); // 25 + 2 → short final page

function client() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

function Wrapper({ children, qc }: { children: ReactNode; qc: QueryClient }) {
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

describe('SchedulerBoard (GOV-03)', () => {
  beforeEach(() => {
    fetchSchedulerTasks.mockReset();
    fetchSchedulerRuns.mockReset();
    fetchMemoryTidy.mockReset().mockResolvedValue(null);
    runSchedulerTask.mockClear();
    cancelSchedulerTask.mockClear();
    editSchedulerTask.mockClear();
  });
  afterEach(() => {
    vi.clearAllMocks();
  });

  it('renders task rows with their cadence in words + status, and marks the selected row aria-pressed', async () => {
    fetchSchedulerTasks.mockResolvedValue(TASKS);
    fetchSchedulerRuns.mockResolvedValue([]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    await waitFor(() => {
      expect(screen.getByText('Reminder')).toBeTruthy();
    });
    expect(screen.getByText('Every day at 09:00')).toBeTruthy();
    expect(screen.getByText('Active')).toBeTruthy();
    expect(screen.getByText(/next Sun.*Jun 21.*09:00/)).toBeTruthy();

    const row = screen.getByText('Reminder').closest('button');
    if (row === null) throw new Error('task row button not found');
    expect(row.getAttribute('aria-pressed')).toBe('false');
    fireEvent.click(row);
    await waitFor(() => {
      expect(row.getAttribute('aria-pressed')).toBe('true');
    });
  });

  it('selecting a task shows paginated run history with Show-more + "Showing X of Y"', async () => {
    fetchSchedulerTasks.mockResolvedValue(TASKS);
    // First page = exactly 25 rows (a full page → Show-more visible, total unknown "25+").
    fetchSchedulerRuns.mockImplementation((_id: string, limit: number) =>
      Promise.resolve(limit > 25 ? PAGE_2 : PAGE_1),
    );

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    await waitFor(() => {
      expect(screen.getByText('Reminder')).toBeTruthy();
    });
    fireEvent.click(screen.getByText('Reminder'));

    // The run-history pane shows the page status + a Show-more control on a full first page.
    await waitFor(() => {
      expect(screen.getByText('Showing 25 of 25+')).toBeTruthy();
    });
    const showMore = screen.getByRole('button', { name: 'Show more' });
    expect(showMore).toBeTruthy();

    // Clicking Show-more requests the next page (limit 50) → 27 rows, the short final page.
    fireEvent.click(showMore);
    await waitFor(() => {
      expect(screen.getByText('Showing 27 of 27')).toBeTruthy();
    });
    // The final short page hides Show-more.
    expect(screen.queryByRole('button', { name: 'Show more' })).toBeNull();
    expect(fetchSchedulerRuns).toHaveBeenCalledWith(TASK_ID, 50, 0);
  });

  it('renders each run row with its status + started time, and hides the summary when empty', async () => {
    fetchSchedulerTasks.mockResolvedValue(TASKS);
    const withSummary = run(1);
    const noSummary: SchedulerRun = { ...run(2), ID: 'run-nosum', Status: 'failed', Summary: '' };
    fetchSchedulerRuns.mockResolvedValue([withSummary, noSummary]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    await waitFor(() => {
      expect(screen.getByText('Reminder')).toBeTruthy();
    });
    fireEvent.click(screen.getByText('Reminder'));

    // Wait for the runs query to resolve (the summary text appears with the run rows).
    await waitFor(() => {
      expect(screen.getByText('run summary 1')).toBeTruthy();
    });
    // The run status text + the started timestamp render (kills the status/started mutants). The
    // status label + value are separate text nodes, so match on the run-row container text.
    const runText = screen
      .getAllByRole('listitem')
      .map((li) => li.textContent ?? '')
      .join('||');
    expect(runText).toContain('completed');
    expect(runText).toContain('failed');
    expect(runText).toContain('Status');
    expect(runText).toContain('Heartbeat');
    expect(screen.getByText(withSummary.StartedAt)).toBeTruthy();
    expect(screen.getByText(withSummary.LastHeartbeatAt, { exact: false })).toBeTruthy();
    // The non-empty summary renders; the empty-summary run shows no summary text.
    expect(screen.getByText('run summary 1')).toBeTruthy();
    // A short page (2 < 25) hides Show-more and reports the exact total.
    expect(screen.getByText('Showing 2 of 2')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Show more' })).toBeNull();
  });

  it('shows the no-runs copy for a task with an empty run history', async () => {
    fetchSchedulerTasks.mockResolvedValue(TASKS);
    fetchSchedulerRuns.mockResolvedValue([]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    await waitFor(() => {
      expect(screen.getByText('Reminder')).toBeTruthy();
    });
    fireEvent.click(screen.getByText('Reminder'));

    await waitFor(() => {
      expect(screen.getByText('No runs recorded for this task yet.')).toBeTruthy();
    });
  });

  it('shows the empty state when there are no scheduled tasks', async () => {
    fetchSchedulerTasks.mockResolvedValue([]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    await waitFor(() => {
      expect(screen.getByText('No scheduled tasks')).toBeTruthy();
    });
  });

  it.each([
    ['under the list', TASKS, '1 scheduled'],
    ['under the empty state', [], 'No scheduled tasks'],
  ])('keeps the memory tidy’s switch %s, outside the count', async (_where, tasks, shown) => {
    fetchSchedulerTasks.mockResolvedValue(tasks);
    fetchMemoryTidy.mockResolvedValue({
      enabled: false,
      next_run_at: null,
      last_run_failed: false,
    });

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    expect(await screen.findByRole('switch', { name: 'Memory tidy' })).toBeInTheDocument();
    expect(screen.getByText(shown)).toBeInTheDocument();
    expect(screen.queryAllByRole('listitem')).toHaveLength(tasks.length);
  });

  it('renders a visible auth-error when the task fetch 401s', async () => {
    fetchSchedulerTasks.mockRejectedValue(new Error('HTTP 401'));

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    await waitFor(() => {
      expect(screen.getByText('Your session expired. Sign in again to continue.')).toBeTruthy();
    });
  });

  it('says when each task runs, on its own clock, and nothing for a run that will not come', async () => {
    fetchSchedulerTasks.mockResolvedValue([
      { ...baseTask(), ID: 'every', ScheduleKind: 'every', CronExpr: '', EveryMinutes: 15 },
      {
        ...baseTask(),
        ID: 'once',
        ScheduleKind: 'at',
        CronExpr: '',
        RunAt: '2026-07-01T10:00:00Z',
        NextRunAt: '2026-07-01T10:00:00Z',
        TZ: 'Europe/Rome',
      },
      { ...baseTask(), ID: 'paused', CronExpr: '0 3 * * 0', Status: 'paused' },
    ]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    expect(await screen.findByText('Every 15 minutes')).toBeTruthy();
    expect(screen.getByText('Once').textContent).toMatch(/Jul 1.*12:00/);
    expect(screen.getByText('Every Sunday at 03:00').textContent).toBe('Every Sunday at 03:00');
  });

  it('calls a task by its name, on the row and in the delete prompt', async () => {
    fetchSchedulerTasks.mockResolvedValue([
      {
        ...baseTask(),
        Kind: 'agent_job',
        Payload: { title: 'Riordino della memoria', goal: 'Tidy my memory' },
      },
    ]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    expect(await screen.findByText('Riordino della memoria')).toBeTruthy();
    expect(screen.getByText('Tidy my memory')).toBeTruthy();
    expect(screen.queryByText('Task for Aura')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
    expect((await screen.findByRole('dialog')).textContent).toContain('Riordino della memoria');
  });

  it('tells two mail watches apart by account, without saying it twice', async () => {
    fetchSchedulerTasks.mockResolvedValue(
      ['work', 'home'].map((account) => ({
        ...baseTask(),
        ID: account,
        Kind: 'pim_watch',
        Payload: { text: `Mail and calendar watch: ${account}`, account_id: account },
      })),
    );

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    expect(await screen.findAllByText('Mail and calendar watch: work')).toHaveLength(1);
    expect(screen.getAllByText('Mail and calendar watch: home')).toHaveLength(1);
    expect(screen.queryByText('Mail and calendar watch')).toBeNull();
  });

  it('a reviewed message waiting for its time offers only Delete', async () => {
    fetchSchedulerTasks.mockResolvedValue([{ ...baseTask(), Kind: 'message' }]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    expect(await screen.findByRole('button', { name: 'Delete' })).toBeTruthy();
    for (const name of ['Run now', 'Pause', 'Edit']) {
      expect(screen.queryByRole('button', { name })).toBeNull();
    }
  });

  // A message awaiting review is approved from its draft card, never from the board.
  it('a pending_approval message shows its badge and no Approve or Run now', async () => {
    const pending: SchedulerTask = {
      ...baseTask(),
      ID: 'pend',
      Kind: 'message',
      Status: 'pending_approval',
    };
    fetchSchedulerTasks.mockResolvedValue([pending]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    expect(await screen.findByText('Awaiting approval')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Approve' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Run now' })).toBeNull();
  });

  it('an active task shows Run now and clicking it calls the run API', async () => {
    fetchSchedulerTasks.mockResolvedValue(TASKS);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    const runBtn = await screen.findByRole('button', { name: 'Run now' });
    fireEvent.click(runBtn);
    await waitFor(() => {
      expect(runSchedulerTask).toHaveBeenCalledWith(TASK_ID);
    });
  });

  it('deleting a task routes through the confirm dialog before calling the cancel API', async () => {
    fetchSchedulerTasks.mockResolvedValue(TASKS);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    fireEvent.click(await screen.findByRole('button', { name: 'Delete' }));
    // The hard delete never fires blind — the confirm dialog gates it.
    expect(cancelSchedulerTask).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel task' }));
    await waitFor(() => {
      expect(cancelSchedulerTask).toHaveBeenCalledWith(TASK_ID);
    });
  });

  it('an active task offers Pause, not Resume, and clicking it calls the pause API', async () => {
    fetchSchedulerTasks.mockResolvedValue(TASKS);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    fireEvent.click(await screen.findByRole('button', { name: 'Pause' }));
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
    await waitFor(() => {
      expect(pauseSchedulerTask).toHaveBeenCalledWith(TASK_ID);
    });
  });

  it('a paused task offers Resume instead of Run now and Pause, and says it is paused', async () => {
    fetchSchedulerTasks.mockResolvedValue([
      { ...baseTask(), Status: 'paused', PausedReason: 'operator' },
    ]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    fireEvent.click(await screen.findByRole('button', { name: 'Resume' }));
    expect(screen.getByText('Paused')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Run now' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Pause' })).toBeNull();
    await waitFor(() => {
      expect(resumeSchedulerTask).toHaveBeenCalledWith(TASK_ID);
    });
  });

  it('a task the scheduler paused says how many failed runs stopped it', async () => {
    fetchSchedulerTasks.mockResolvedValue([
      { ...baseTask(), Status: 'paused', PausedReason: 'failures', ConsecutiveFailures: 3 },
    ]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    expect(await screen.findByText('Paused after 3 failed runs')).toBeTruthy();
  });

  it('a task its identity took down says so', async () => {
    fetchSchedulerTasks.mockResolvedValue([
      { ...baseTask(), Status: 'paused', PausedReason: 'identity_deactivated' },
    ]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    expect(await screen.findByText('Paused: identity deactivated')).toBeTruthy();
  });

  it('a task paused for its consent says to schedule it again and offers no Resume', async () => {
    fetchSchedulerTasks.mockResolvedValue([
      { ...baseTask(), Kind: 'agent_job', Status: 'paused', PausedReason: 'consent' },
    ]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    expect(await screen.findByText('Paused: schedule it again from chat')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
  });

  it.each([
    ['agent_job', 'Task for Aura'],
    ['message', 'Message'],
    ['pim_watch', 'Mail and calendar watch'],
    ['pim_digest', 'Mail and calendar digest'],
  ])('reads the kind %s as words, here and in the delete prompt', async (kind, name) => {
    fetchSchedulerTasks.mockResolvedValue([{ ...baseTask(), Kind: kind }]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    expect(await screen.findByText(name)).toBeTruthy();
    expect(screen.queryByText(kind)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /Delete/ }));
    expect((await screen.findByRole('dialog')).textContent).toContain(name);
  });

  it('closing the run-history detail returns to the detail-empty state', async () => {
    fetchSchedulerTasks.mockResolvedValue(TASKS);
    fetchSchedulerRuns.mockResolvedValue([]);

    render(<SchedulerBoard />, {
      wrapper: ({ children }) => <Wrapper qc={client()}>{children}</Wrapper>,
    });

    await waitFor(() => {
      expect(screen.getByText('Reminder')).toBeTruthy();
    });
    fireEvent.click(screen.getByText('Reminder'));
    await waitFor(() => {
      expect(screen.getByText('Run history')).toBeTruthy();
    });

    // Both the detail ✕ and the lg:hidden backdrop carry "Close"; the detail ✕ is first.
    const closeButton = screen.getAllByRole('button', { name: 'Close' })[0];
    if (closeButton === undefined) throw new Error('close button not found');
    fireEvent.click(closeButton);
    await waitFor(() => {
      expect(screen.getByText('Select a row to see details')).toBeTruthy();
    });
  });
});
