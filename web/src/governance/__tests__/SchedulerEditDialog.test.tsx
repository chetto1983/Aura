import { describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import type { SchedulerTask } from '../governanceApi';
import { chooseOption, optionNames, shownOption } from '../../test/chooseOption';

// SchedulerEditDialog test (fix-plan 2.1 / operator BUG-2). The notify dropdown is the only
// place an operator can name a delivery route, and until now it offered whatsapp, email and
// stdout — so an operator whose one live channel is Telegram had no way to ask for it, and
// the scheduled output went to a server console nobody reads.

const editSchedulerTask = vi.fn<(id: string, req: unknown) => Promise<void>>(() =>
  Promise.resolve(),
);

vi.mock('../governanceApi', () => ({
  editSchedulerTask: (id: string, req: unknown) => editSchedulerTask(id, req),
}));

const { SchedulerEditDialog } = await import('../SchedulerEditDialog');

const TASK: SchedulerTask = {
  ID: '11111111-1111-1111-1111-111111111111',
  Kind: 'reminder',
  ScheduleKind: 'cron',
  CronExpr: '0 9 * * *',
  EveryMinutes: 0,
  RunAt: '0001-01-01T00:00:00Z',
  TZ: 'Europe/Rome',
  Status: 'active',
  NextRunAt: '2026-08-01T09:00:00Z',
  NotifyRoute: 'stdout',
} as SchedulerTask;

function wrapper({ children }: { readonly children: ReactNode }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

describe('SchedulerEditDialog', () => {
  // No Email: a mail later is the mail tool's send_at (plan 2026-12-14, decision 15).
  it('offers telegram alongside the other delivery routes, and no email', async () => {
    render(<SchedulerEditDialog task={TASK} open onClose={vi.fn()} />, { wrapper });

    expect(await optionNames('Where to answer')).toEqual([
      'In the chat',
      'Telegram',
      'WhatsApp',
      'Run history only',
    ]);
  });

  it('submits the chosen telegram route', async () => {
    render(<SchedulerEditDialog task={TASK} open onClose={vi.fn()} />, { wrapper });

    await chooseOption('Where to answer', 'Telegram');
    fireEvent.click(screen.getByRole('button', { name: /salva|save/i }));

    // react-query's mutate() defers the mutationFn, so the call lands after this tick.
    await waitFor(() => {
      expect(editSchedulerTask).toHaveBeenCalledWith(
        TASK.ID,
        expect.objectContaining({ notify: 'telegram' }),
      );
    });
  });

  const JOB: SchedulerTask = {
    ...TASK,
    Kind: 'agent_job',
    CronExpr: '0 3 * * 0',
    NotifyRoute: 'stdout',
    Payload: { goal: 'Tidy my memory', title: 'Riordino', keep_results: true },
  };

  async function saved(): Promise<unknown> {
    editSchedulerTask.mockClear();
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => {
      expect(editSchedulerTask).toHaveBeenCalledTimes(1);
    });
    return editSchedulerTask.mock.calls[0]?.[1];
  }

  it('moves a job to another hour and keeps the rest of it', async () => {
    render(<SchedulerEditDialog task={JOB} open onClose={vi.fn()} />, { wrapper });

    expect(screen.getByLabelText<HTMLInputElement>('Name').value).toBe('Riordino');
    expect(shownOption('When')).toBe('Every week');
    expect(shownOption('Day')).toBe('Sunday');
    expect(screen.getByText(/^Next run: Sun/)).toBeTruthy();
    fireEvent.change(screen.getByLabelText('Time'), { target: { value: '04:30' } });

    expect(await saved()).toEqual({
      schedule_kind: 'cron',
      cron: '30 4 * * 0',
      tz: 'Europe/Rome',
      notify: 'stdout',
      payload: { goal: 'Tidy my memory', title: 'Riordino', keep_results: true },
    });
  });

  it('renames a job, rewords it and picks another cadence by name', async () => {
    render(<SchedulerEditDialog task={JOB} open onClose={vi.fn()} />, { wrapper });

    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Memoria' } });
    fireEvent.change(screen.getByLabelText('What it does'), { target: { value: 'Tidy it' } });
    await chooseOption('Day', 'Friday');
    await chooseOption('When', 'Monday to Friday');

    expect(await saved()).toMatchObject({
      cron: '0 3 * * 1-5',
      payload: { goal: 'Tidy it', title: 'Memoria', keep_results: true },
    });
  });

  it('opens an unusual cron as custom and sends it back unchanged', async () => {
    render(
      <SchedulerEditDialog task={{ ...JOB, CronExpr: '0 9 * * 1,3' }} open onClose={vi.fn()} />,
      {
        wrapper,
      },
    );

    expect(shownOption('When')).toBe('Custom');
    expect(screen.getByLabelText<HTMLInputElement>('Cron expression').value).toBe('0 9 * * 1,3');
    expect(await saved()).toMatchObject({ schedule_kind: 'cron', cron: '0 9 * * 1,3' });
  });

  it('does not save a date that has passed, a short interval or an unknown time zone', async () => {
    render(
      <SchedulerEditDialog
        task={{ ...JOB, ScheduleKind: 'at', CronExpr: '', RunAt: '2026-01-01T09:00:00Z' }}
        open
        onClose={vi.fn()}
      />,
      { wrapper },
    );
    const save = screen.getByRole<HTMLButtonElement>('button', { name: 'Save changes' });

    expect(save.disabled).toBe(true);
    expect(screen.getByRole('alert').textContent).toContain('That time has passed');
    await chooseOption('When', 'Every N minutes');
    expect(save.disabled).toBe(false);
    expect(screen.queryByRole('alert')).toBeNull();
    fireEvent.change(screen.getByLabelText(/Minutes between runs/), { target: { value: '4' } });
    expect(save.disabled).toBe(true);
    await chooseOption('When', 'Every day');
    expect(save.disabled).toBe(false);
    fireEvent.change(screen.getByLabelText('Timezone'), { target: { value: 'Roma' } });
    expect(save.disabled).toBe(true);
  });

  it('names no next run for a paused task, which still saves', async () => {
    render(<SchedulerEditDialog task={{ ...JOB, Status: 'paused' }} open onClose={vi.fn()} />, {
      wrapper,
    });

    expect(screen.queryByText(/^Next run/)).toBeNull();
    expect(await saved()).toMatchObject({ cron: '0 3 * * 0' });
  });

  it('asks a mail digest only when and where, and leaves its payload alone', async () => {
    render(
      <SchedulerEditDialog
        task={{ ...JOB, Kind: 'pim_digest', Payload: { account: 'a' } }}
        open
        onClose={vi.fn()}
      />,
      { wrapper },
    );

    expect(screen.getByText('Mail and calendar digest')).toBeTruthy();
    expect(screen.queryByLabelText('Name')).toBeNull();
    expect(await saved()).not.toHaveProperty('payload');
  });
});
