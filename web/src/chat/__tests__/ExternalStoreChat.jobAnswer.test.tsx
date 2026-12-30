import { act, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n'; // side-effect: initialise i18next so t() resolves keys
import { ExternalStoreChat } from '../ExternalStoreChat';
import type { CoordinatorRunStatus } from '../workers/workerStream';

const watched = vi.hoisted(() => ({ coordinator: undefined as CoordinatorRunStatus | undefined }));
vi.mock('../workers/useWorkerStatuses', () => ({
  useWorkerStatuses: () => ({ statuses: new Map(), coordinator: watched.coordinator }),
}));

const json = (value: unknown) =>
  new Response(JSON.stringify(value), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });

afterEach(() => {
  vi.unstubAllGlobals();
  watched.coordinator = undefined;
});

describe('the answer to a background job', () => {
  // The person has the chat open and sent nothing: the run is the server's own.
  it('shows in the open chat as it is written, and stays once when it is over', async () => {
    const turns = [
      { id: 'msg-1', role: 'user', content: 'Confronta i prezzi' },
      { id: 'msg-2', role: 'assistant', content: 'Me ne occupo.' },
    ];
    let live: string | undefined;
    let write: (frame: Record<string, unknown>) => void = () => undefined;
    let end: () => void = () => undefined;
    let attached = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (url.startsWith('/threads/')) {
          return Promise.resolve(json({ type: 'MESSAGES_SNAPSHOT', messages: [...turns] }));
        }
        if (url === '/api/conversations/conv-1') {
          return Promise.resolve(json({ ID: 'conv-1', Status: 'active', live_run_id: live }));
        }
        if (url === '/agent/runs/run-job/events') {
          attached += 1;
          let id = 0;
          return Promise.resolve(
            new Response(
              new ReadableStream<Uint8Array>({
                start(controller) {
                  write = (frame) => {
                    id += 1;
                    const text = `event: ${String(frame.type)}\nid: ${String(id)}\ndata: ${JSON.stringify(frame)}\n\n`;
                    controller.enqueue(new TextEncoder().encode(text));
                  };
                  end = () => {
                    controller.close();
                  };
                  write({ type: 'RUN_STARTED', threadId: 'conv-1', runId: 'run-job' });
                },
              }),
              { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
            ),
          );
        }
        return Promise.resolve(json([]));
      }),
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    // The files' panel beside the chat has read its list: the answer may bring one more.
    client.setQueryData(['assets', 'conv-1'], []);
    const chat = () => (
      <QueryClientProvider client={client}>
        <ExternalStoreChat threadId="conv-1" />
      </QueryClientProvider>
    );
    const view = render(chat());
    await screen.findByText('Me ne occupo.');

    live = 'run-job';
    watched.coordinator = { run_id: 'run-job', status: 'running' };
    view.rerender(chat());
    await waitFor(() => {
      expect(attached).toBe(1);
    });
    act(() => {
      write({ type: 'TEXT_MESSAGE_START', messageId: 'live' });
      write({ type: 'TEXT_MESSAGE_CONTENT', messageId: 'live', delta: 'Rossi chiede' });
    });
    expect(await screen.findByText('Rossi chiede')).toBeTruthy();

    act(() => {
      write({ type: 'TEXT_MESSAGE_CONTENT', messageId: 'live', delta: ' 12 €.' });
      write({ type: 'TEXT_MESSAGE_END', messageId: 'live' });
      write({
        type: 'RUN_FINISHED',
        threadId: 'conv-1',
        runId: 'run-job',
        outcome: { type: 'success' },
      });
      end();
    });
    turns.push({ id: 'msg-4', role: 'assistant', content: 'Rossi chiede 12 €.' });
    live = undefined;
    watched.coordinator = { run_id: 'run-job', status: 'finished' };
    view.rerender(chat());
    await screen.findByText('Rossi chiede 12 €.');
    await act(() => new Promise((settled) => setTimeout(settled, 100)));
    expect(screen.getAllByText('Rossi chiede 12 €.')).toHaveLength(1);
    expect(screen.getByText('Me ne occupo.')).toBeTruthy();
    expect(screen.queryByText('2 / 2')).toBeNull();
    expect(attached).toBe(1);
    expect(client.getQueryState(['assets', 'conv-1'])?.isInvalidated).toBe(true);
  });
});
