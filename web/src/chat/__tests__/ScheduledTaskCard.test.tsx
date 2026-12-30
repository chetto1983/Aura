import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import { ScheduledTaskSheetProvider } from '../../activity/ScheduledTaskSheetProvider';
import { ID, REMINDER, serveScheduler } from '../../test/schedulerServer';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { jsonResponse } from './chatTestHarness';

beforeEach(async () => {
  await i18n.changeLanguage('it');
});

afterEach(() => {
  vi.unstubAllGlobals();
});

const OTHER = '01a221d9-2502-7170-afd4-b4ae70dbd81c';

const call = (id: string, taskId: string, name: string) => ({
  id,
  type: 'function',
  function: { name: 'task', arguments: '{"action":"schedule"}' },
  display: {
    type: 'scheduled_task',
    tool_call_id: id,
    scheduled_task: { taskId, name, kind: 'reminder' },
  },
});

const HISTORY = [
  { id: 'msg-1', role: 'user', content: 'ricordami due cose' },
  {
    id: 'msg-2',
    role: 'assistant',
    content: '',
    toolCalls: [call('c1', ID, 'Innaffiare il basilico'), call('c2', OTHER, 'Calcolo')],
  },
  { id: 'msg-3', role: 'tool', toolCallId: 'c1', content: 'scheduled' },
  { id: 'msg-4', role: 'tool', toolCallId: 'c2', content: 'scheduled' },
  { id: 'msg-5', role: 'assistant', content: 'Fatto.' },
  { id: 'msg-6', role: 'assistant', content: 'innaffia il basilico' },
];

function open() {
  serveScheduler([REMINDER]);
  const scheduler = vi.mocked(fetch).getMockImplementation();
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url.startsWith('/threads/')) {
        return Promise.resolve(jsonResponse({ type: 'MESSAGES_SNAPSHOT', messages: HISTORY }));
      }
      if (url.startsWith('/api/governance/scheduler')) return scheduler?.(url, init);
      if (/^\/api\/conversations\/[^/]+$/.test(url)) {
        return Promise.resolve(jsonResponse({ ID: 'c', TitleSet: true }));
      }
      return Promise.resolve(jsonResponse([]));
    }),
  );
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <ScheduledTaskSheetProvider>
        <ExternalStoreChat threadId="c" />
      </ScheduledTaskSheetProvider>
    </QueryClientProvider>,
  );
}

const cards = () => screen.queryAllByRole('article');

describe('the card of a scheduled task in the chat', () => {
  it('stands under the answer that made it, one for each task', async () => {
    open();
    await waitFor(() => {
      expect(cards()).toHaveLength(2);
    });
    const answer = screen.getByText('Fatto.').closest('[data-message-id]');
    expect(cards().every((card) => answer?.contains(card))).toBe(true);
    const [first] = cards();
    if (first === undefined) throw new Error('no card');
    expect(within(first).getByText('Innaffiare il basilico')).toBeInTheDocument();
    expect(within(first).getByText('Attività programmata')).toBeInTheDocument();
    expect(within(first).getAllByRole('button')).toHaveLength(1);
    expect(document.body.textContent).not.toContain(ID);
  });

  it('opens the task, and gives the focus back to its button', async () => {
    open();
    const opener = (
      await screen.findAllByRole('button', { name: 'Visualizza attività programmata' })
    )[0];
    if (opener === undefined) throw new Error('no button');
    expect(opener).toHaveAccessibleDescription('Innaffiare il basilico');
    opener.focus();
    fireEvent.click(opener);
    const sheet = await screen.findByRole('dialog', { name: 'Innaffiare il basilico' });
    fireEvent.keyDown(sheet, { key: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await waitFor(() => {
      expect(opener).toHaveFocus();
    });
  });
});
