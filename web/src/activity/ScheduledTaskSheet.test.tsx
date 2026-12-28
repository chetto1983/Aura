import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider, onlineManager } from '@tanstack/react-query';
import i18n from '../i18n/i18n';
import type { SchedulerTask } from '../governance/schedulerApi';
import { ID, REMINDER, run, serveScheduler } from '../test/schedulerServer';
import { ScheduledTaskSheet } from './ScheduledTaskSheet';
import type { OpenedTask } from './scheduledTaskSheetContext';
import { openedFrom } from './scheduledTaskState';

beforeEach(async () => {
  await i18n.changeLanguage('it');
});

afterEach(() => {
  onlineManager.setOnline(true);
  vi.unstubAllGlobals();
});

const STORED: OpenedTask = { taskId: ID, name: 'Innaffiare il basilico', kind: 'reminder' };
const PAST = '2020-01-01T09:00:00Z';
const FUTURE = '2090-01-01T09:00:00Z';
const UUID = /[0-9a-f]{8}-[0-9a-f]{4}-/;

function open(stored: OpenedTask = STORED) {
  const onClose = vi.fn();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <ScheduledTaskSheet task={stored} onClose={onClose} />
    </QueryClientProvider>,
  );
  return { onClose, client };
}

const sheet = () => screen.getByRole('dialog', { name: 'Innaffiare il basilico' });
const button = (name: string) => screen.queryByRole('button', { name });
const toggle = () => screen.queryByRole('switch', { name: 'Attiva' });
const row = (over: Partial<SchedulerTask>): SchedulerTask => ({ ...REMINDER, ...over });

describe('the sheet of a scheduled task', () => {
  it('says its name, when it runs in words, and its last five runs', async () => {
    serveScheduler(
      [REMINDER],
      Array.from({ length: 7 }, (_, i) =>
        run({ ID: `r${String(i)}`, Status: i === 0 ? 'failed' : 'completed' }),
      ),
    );
    open();
    expect(await screen.findByText('Ogni giorno alle 09:30')).toBeInTheDocument();
    expect(within(sheet()).getByText('Programmato')).toBeInTheDocument();
    expect(toggle()).toBeChecked();
    expect(await screen.findByRole('heading', { name: 'Ultime volte' })).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getAllByRole('listitem')).toHaveLength(5);
    });
    expect(screen.getByText('Non riuscita')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Vedi altro' }));
    await waitFor(() => {
      expect(screen.getAllByRole('listitem')).toHaveLength(7);
    });
    expect(button('Vedi altro')).toBeNull();
    expect(document.body.textContent).not.toMatch(UUID);
  });

  it('says when a one-off runs', async () => {
    serveScheduler([row({ ScheduleKind: 'at', CronExpr: '', RunAt: FUTURE, NextRunAt: FUTURE })]);
    open();
    expect(await screen.findByText(/^Una volta · .*2090|^Una volta · .*gen/)).toBeInTheDocument();
  });

  it('pauses and resumes at once, and a second press waits for the first', async () => {
    const server = serveScheduler();
    let release: () => void = () => undefined;
    server.hold = new Promise<void>((resolve) => {
      release = resolve;
    });
    open();
    await screen.findByText('Ogni giorno alle 09:30');
    fireEvent.click(screen.getByRole('switch'));
    await waitFor(() => {
      expect(toggle()).not.toBeChecked();
    });
    fireEvent.click(screen.getByRole('switch'));
    release();
    await waitFor(() => {
      expect(toggle()).toBeEnabled();
    });
    expect(server.calls).toEqual(['POST pause']);
    expect(button('Esegui ora')).toBeNull();
    fireEvent.click(screen.getByRole('switch'));
    await waitFor(() => {
      expect(toggle()).toBeChecked();
    });
    expect(server.calls).toEqual(['POST pause', 'POST resume']);
  });

  it('puts the switch back and says so when the change fails, in no technical words', async () => {
    const server = serveScheduler();
    server.refuse = 409;
    open();
    await screen.findByText('Ogni giorno alle 09:30');
    fireEvent.click(screen.getByRole('switch'));
    expect(await screen.findByRole('alert')).toHaveTextContent('Non è riuscito. Riprova.');
    expect(toggle()).toBeChecked();
    expect(document.body.textContent).not.toMatch(UUID);
  });

  it('fails at once with no network, instead of waiting to send it later', async () => {
    serveScheduler();
    open();
    await screen.findByText('Ogni giorno alle 09:30');
    onlineManager.setOnline(false);
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new TypeError('Failed to fetch'))),
    );
    fireEvent.click(screen.getByRole('switch'));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(toggle()).toBeChecked();
  });

  const starting = () => screen.queryByRole('button', { name: 'Parte tra poco…' });

  it('runs it now once, and says so until the run shows', async () => {
    const server = serveScheduler([REMINDER], [run({})]);
    const { client } = open();
    await screen.findByText('Riuscita');
    fireEvent.click(screen.getByRole('button', { name: 'Esegui ora' }));
    await waitFor(() => {
      expect(starting()).toBeDisabled();
    });
    await waitFor(() => {
      expect(server.calls).toEqual(['POST run']);
    });
    await client.invalidateQueries();
    const waiting = starting();
    if (waiting === null) throw new Error('the button came back before the run');
    fireEvent.click(waiting);
    server.runs = [run({ ID: 'r2', Status: 'running' }), run({})];
    await client.invalidateQueries();
    await waitFor(() => {
      expect(button('Esegui ora')).toBeEnabled();
    });
    expect(server.calls).toEqual(['POST run']);
  });

  it('gives the button back after 45 seconds with no run to show', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      serveScheduler();
      open();
      await screen.findByText('Niente');
      fireEvent.click(screen.getByRole('button', { name: 'Esegui ora' }));
      await act(() => vi.advanceTimersByTimeAsync(40_000));
      expect(starting()).toBeDisabled();
      await act(() => vi.advanceTimersByTimeAsync(6_000));
      expect(button('Esegui ora')).toBeEnabled();
    } finally {
      vi.useRealTimers();
    }
  });

  it('gives the button back at once when the run was refused', async () => {
    serveScheduler().refuse = 409;
    open();
    await screen.findByText('Niente');
    fireEvent.click(screen.getByRole('button', { name: 'Esegui ora' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(button('Esegui ora')).toBeEnabled();
  });

  it('does not wait again for a refused run when the next verb fails too', async () => {
    const server = serveScheduler();
    server.refuse = 409;
    open();
    await screen.findByText('Niente');
    fireEvent.click(screen.getByRole('button', { name: 'Esegui ora' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('switch'));
    await waitFor(() => {
      expect(server.calls).toEqual(['POST run', 'POST pause']);
    });
    expect(starting()).toBeNull();
    expect(button('Esegui ora')).toBeEnabled();
  });

  it('takes no run before the past runs are read', async () => {
    const server = serveScheduler([REMINDER], [run({})]);
    let release: () => void = () => undefined;
    server.holdRuns = new Promise<void>((resolve) => {
      release = resolve;
    });
    open();
    await screen.findByText('Ogni giorno alle 09:30');
    expect(button('Esegui ora')).toBeDisabled();
    release();
    await waitFor(() => {
      expect(button('Esegui ora')).toBeEnabled();
    });
  });

  it('runs it when the past runs cannot be read, and waits for one that is running', async () => {
    const server = serveScheduler([REMINDER], [run({})]);
    server.failRuns = true;
    const { client } = open();
    await screen.findByRole('alert');
    let release: () => void = () => undefined;
    server.holdRuns = new Promise<void>((resolve) => {
      release = resolve;
    });
    void client.invalidateQueries();
    await act(() => new Promise((done) => setTimeout(done, 0)));
    expect(button('Esegui ora')).toBeEnabled();
    fireEvent.click(screen.getByRole('button', { name: 'Esegui ora' }));
    server.failRuns = false;
    release();
    await screen.findByText('Riuscita');
    expect(starting()).toBeDisabled();
    server.runs = [run({ ID: 'r2', Status: 'running' }), run({})];
    await client.invalidateQueries();
    await waitFor(() => {
      expect(button('Esegui ora')).toBeEnabled();
    });
  });

  it('asks once before deleting, then says it is deleted and offers nothing', async () => {
    const server = serveScheduler([
      row({ ScheduleKind: 'at', CronExpr: '', RunAt: PAST, NextRunAt: FUTURE }),
    ]);
    open({ ...STORED, at: PAST });
    fireEvent.click(await screen.findByRole('button', { name: 'Elimina' }));
    const ask = screen.getByRole('dialog', { name: 'Eliminare «Innaffiare il basilico»?' });
    expect(ask).toHaveTextContent('Non arriverà più.');
    expect(within(ask).getByRole('button', { name: 'Mantieni' })).toHaveFocus();
    expect(server.calls).toEqual([]);
    fireEvent.click(within(ask).getByRole('button', { name: 'Elimina' }));
    expect(await screen.findByText('Eliminata')).toBeInTheDocument();
    expect(server.calls).toEqual(['DELETE']);
    expect(toggle()).toBeNull();
    expect(button('Esegui ora')).toBeNull();
    expect(button('Elimina')).toBeNull();
  });

  it.each([
    ['a one-off whose time has passed', { at: PAST }, 'Finita'],
    ['a one-off whose time is to come', { at: FUTURE }, 'Eliminata'],
    ['a recurring task', {}, 'Eliminata'],
  ])('says what became of %s that is gone', async (_, stored, word) => {
    serveScheduler([]);
    open({ ...STORED, ...stored });
    expect(await screen.findByText(word)).toBeInTheDocument();
    expect(sheet()).toBeInTheDocument();
    expect(toggle()).toBeNull();
    expect(screen.queryByRole('button', { name: /Esegui|Elimina/ })).toBeNull();
  });

  it('says finished, not deleted, for a one-off it has just been asked to run', async () => {
    const server = serveScheduler([
      row({ ScheduleKind: 'at', CronExpr: '', RunAt: FUTURE, NextRunAt: FUTURE }),
    ]);
    const { client } = open({ ...STORED, at: FUTURE });
    await screen.findByText('Niente');
    fireEvent.click(screen.getByRole('button', { name: 'Esegui ora' }));
    await waitFor(() => {
      expect(server.calls).toEqual(['POST run']);
    });
    server.tasks = [];
    await client.invalidateQueries();
    expect(await screen.findByText('Finita')).toBeInTheDocument();
  });

  it('says a one-off that ran and is still listed is finished', async () => {
    serveScheduler(
      [row({ ScheduleKind: 'at', CronExpr: '', RunAt: PAST, NextRunAt: '0001-01-01T00:00:00Z' })],
      [run({})],
    );
    open();
    expect(await screen.findByText('Finita')).toBeInTheDocument();
    expect(toggle()).toBeNull();
    expect(screen.queryByRole('button', { name: /Esegui|Elimina/ })).toBeNull();
  });

  it('says a one-off that is running is running, not finished', async () => {
    serveScheduler(
      [row({ ScheduleKind: 'at', CronExpr: '', RunAt: PAST, NextRunAt: '0001-01-01T00:00:00Z' })],
      [run({ Status: 'running' })],
    );
    open();
    expect(await screen.findByText('In corso')).toBeInTheDocument();
    expect(screen.queryByText('Finita')).toBeNull();
    expect(screen.queryByRole('button', { name: /Esegui|Elimina/ })).toBeNull();
  });

  it.each<[string, Partial<SchedulerTask>, boolean, boolean, boolean]>([
    ['a scheduled message', { Kind: 'message' }, false, false, true],
    ['a task waiting for approval', { Status: 'pending_approval' }, false, false, true],
    [
      'a task paused for its consent',
      { Status: 'paused', PausedReason: 'consent' },
      false,
      false,
      true,
    ],
    [
      'a paused one-off whose time has passed',
      { Status: 'paused', ScheduleKind: 'at', RunAt: PAST },
      false,
      false,
      true,
    ],
  ])('offers for %s only what the server allows', async (_, over, switched, runs, deletes) => {
    serveScheduler([row(over)]);
    open({ taskId: ID, name: '', kind: over.Kind ?? 'reminder' });
    await screen.findByRole('heading', { name: 'Ultime volte' });
    expect(screen.queryByRole('switch') !== null).toBe(switched);
    expect(button('Esegui ora') !== null).toBe(runs);
    expect(button('Elimina') !== null).toBe(deletes);
    expect(screen.getByRole('dialog').textContent).not.toMatch(/_/);
  });

  // The list route holds only what a person can cancel: reminders, jobs and messages.
  it('shows the memory tidy from the panel’s own row, and offers nothing', async () => {
    serveScheduler([], [run({})]);
    const tidy = row({ Kind: 'memory_tidy', CronExpr: '0 3 * * 0', Payload: {} });
    open(openedFrom(tidy));
    expect(await screen.findByText('Ogni domenica alle 03:00')).toBeInTheDocument();
    expect(await screen.findByText('Riuscita')).toBeInTheDocument();
    expect(screen.queryByText(/Eliminata|Finita/)).toBeNull();
    expect(screen.queryByRole('switch')).toBeNull();
    expect(screen.queryByRole('button', { name: /Esegui|Elimina/ })).toBeNull();
  });

  it('can still delete a one-off that fired and left no run', async () => {
    serveScheduler([
      row({ ScheduleKind: 'at', CronExpr: '', RunAt: PAST, NextRunAt: '0001-01-01T00:00:00Z' }),
    ]);
    open();
    await screen.findByText('Niente');
    expect(button('Elimina')).not.toBeNull();
    expect(button('Esegui ora')).toBeNull();
    expect(toggle()).toBeNull();
    expect(screen.queryByText('Finita')).toBeNull();
  });

  it('names a message by its title, never by the words first asked', async () => {
    serveScheduler([row({ Kind: 'message', Payload: { text: 'ci vediamo alle 8' } })]);
    open({ taskId: ID, name: '', kind: 'message' });
    await screen.findByRole('heading', { name: 'Ultime volte' });
    expect(screen.getByRole('dialog', { name: 'Messaggio' })).toBeInTheDocument();
    expect(document.body.textContent).not.toContain('ci vediamo alle 8');
  });

  it('keeps the words of a message approved as it was, loading, loaded and gone', async () => {
    const words = 'ci vediamo alle 8';
    serveScheduler([row({ Kind: 'message', Payload: { text: words } })]);
    open({ taskId: ID, name: words, kind: 'message' });
    const named = () => screen.queryByRole('dialog', { name: words });
    expect(named()).not.toBeNull();
    await screen.findByRole('heading', { name: 'Ultime volte' });
    expect(named()).not.toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Elimina' }));
    const ask = screen.getByRole('dialog', { name: `Eliminare «${words}»?` });
    fireEvent.click(within(ask).getByRole('button', { name: 'Elimina' }));
    expect(await screen.findByText('Eliminata')).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: 'Ultime volte' })).toBeNull();
    });
    expect(named()).not.toBeNull();
  });

  it('asks about a task with no name without inventing one', async () => {
    serveScheduler([row({ Payload: {} })]);
    open({ ...STORED, name: '' });
    fireEvent.click(await screen.findByRole('button', { name: 'Elimina' }));
    expect(screen.getByRole('dialog', { name: 'Eliminare questa attività?' })).toBeInTheDocument();
  });

  it('keeps the delete on its way when the switch is pressed meanwhile', async () => {
    const server = serveScheduler([
      row({ ScheduleKind: 'at', CronExpr: '', RunAt: FUTURE, NextRunAt: FUTURE }),
    ]);
    let release: () => void = () => undefined;
    server.hold = new Promise<void>((resolve) => {
      release = resolve;
    });
    open({ ...STORED, at: PAST });
    fireEvent.click(await screen.findByRole('button', { name: 'Elimina' }));
    fireEvent.click(screen.getByRole('button', { name: 'Elimina' }));
    await waitFor(() => {
      expect(server.calls).toEqual(['DELETE']);
    });
    fireEvent.click(screen.getByRole('switch'));
    release();
    expect(await screen.findByText('Eliminata')).toBeInTheDocument();
  });

  it('keeps its runs apart from the board’s, whose page is one row shorter', async () => {
    serveScheduler([REMINDER], [run({})]);
    const { client } = open();
    await screen.findByText('Riuscita');
    expect(client.getQueryData(['governance', 'scheduler', 'runs', ID, 5])).toBeUndefined();
  });

  it('shows a failed read in plain words', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{"error":"boom"}', { status: 502 }))),
    );
    open();
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByText('Eliminata')).toBeNull();
  });

  it('says it is gone when another device deleted it while it was open', async () => {
    const server = serveScheduler();
    open();
    await screen.findByText('Ogni giorno alle 09:30');
    server.tasks = [];
    server.refuse = 404;
    fireEvent.click(screen.getByRole('switch'));
    expect(await screen.findByText('Eliminata')).toBeInTheDocument();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(toggle()).toBeNull();
  });

  it('writes markup in a name as words', async () => {
    const name = '<img src=x onerror=alert(1)>';
    serveScheduler([row({ Payload: { title: name } })]);
    open({ ...STORED, name });
    expect(await screen.findByRole('dialog', { name })).toBeInTheDocument();
    expect(document.querySelector('img')).toBeNull();
  });

  it('closes on Escape, and takes the focus in', async () => {
    serveScheduler();
    const { onClose } = open();
    await screen.findByText('Ogni giorno alle 09:30');
    expect(sheet().contains(document.activeElement)).toBe(true);
    fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' });
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
