import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../i18n/i18n';
import { snapshot } from '../test/activityServer';
import { REMINDER, serveScheduler } from '../test/schedulerServer';
import { ActivityPanel } from './ActivityPanel';
import { ScheduledTaskSheetProvider } from './ScheduledTaskSheetProvider';

vi.mock('../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: false }),
}));

beforeEach(async () => {
  await i18n.changeLanguage('it');
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('the activity panel’s upcoming rows', () => {
  it('open the task’s sheet for a member', async () => {
    serveScheduler();
    const scheduler = vi.mocked(fetch).getMockImplementation();
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (url.startsWith('/api/governance/scheduler')) return scheduler?.(url, init);
        const body = url.startsWith('/api/activity') ? snapshot({ upcoming: [REMINDER] }) : [];
        return Promise.resolve(new Response(JSON.stringify(body)));
      }),
    );
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <ScheduledTaskSheetProvider>
            <ActivityPanel onClose={vi.fn()} onOpenBoard={vi.fn()} />
          </ScheduledTaskSheetProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    fireEvent.click(await screen.findByRole('button', { name: 'Innaffiare il basilico' }));
    expect(
      await screen.findByRole('dialog', { name: 'Innaffiare il basilico' }),
    ).toBeInTheDocument();
    expect(await screen.findByRole('switch', { name: 'Attiva' })).toBeChecked();
  });

  it.each([
    ['', false],
    [', not to a card of it in the thread', true],
  ])('take the focus back into the panel when the row is gone%s', async (_, carded) => {
    const server = serveScheduler();
    const scheduler = vi.mocked(fetch).getMockImplementation();
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (url.startsWith('/api/governance/scheduler')) return scheduler?.(url, init);
        const body = url.startsWith('/api/activity') ? snapshot({ upcoming: server.tasks }) : [];
        return Promise.resolve(new Response(JSON.stringify(body)));
      }),
    );
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <ScheduledTaskSheetProvider>
            {carded ? <button type="button" data-task-opener={REMINDER.ID} /> : null}
            <ActivityPanel onClose={vi.fn()} onOpenBoard={vi.fn()} />
          </ScheduledTaskSheetProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    const row = await screen.findByRole('button', { name: 'Innaffiare il basilico' });
    row.focus();
    fireEvent.click(row);
    fireEvent.click(await screen.findByRole('button', { name: 'Elimina' }));
    fireEvent.click(screen.getByRole('button', { name: 'Elimina' }));
    await screen.findByText('Eliminata');
    await waitFor(() => {
      expect(row).not.toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: 'Chiudi' }));
    await waitFor(() => {
      expect(document.activeElement?.closest('[data-approvals-panel]')).not.toBeNull();
    });
  });

  it('open nothing for the installation’s own work', async () => {
    const backup = { ...REMINDER, Kind: 'backup_postgres', Payload: { title: 'Copia' } };
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        const body = url.startsWith('/api/activity') ? snapshot({ upcoming: [backup] }) : [];
        return Promise.resolve(new Response(JSON.stringify(body)));
      }),
    );
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <ActivityPanel onClose={vi.fn()} onOpenBoard={vi.fn()} />
        </MemoryRouter>
      </QueryClientProvider>,
    );
    expect(await screen.findByText('Copia')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Copia' })).toBeNull();
  });
});
