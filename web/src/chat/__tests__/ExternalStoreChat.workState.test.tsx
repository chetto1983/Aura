import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { ExternalStoreChat } from '../ExternalStoreChat';
import {
  isHistoryURL,
  jsonResponse,
  messagesSnapshotResponse,
  renderChat,
  sseResponse,
  withTurnSeqs,
} from './chatTestHarness';

// What closes a turn's opened line in the whole chat: another thread, a regenerate, another branch.

afterEach(() => {
  vi.unstubAllGlobals();
});

const call = (id: string) => ({
  id,
  type: 'function',
  function: { name: 'web_search', arguments: '{"query":"q"}' },
});

/** A question and the turn that answered it with two calls, from `seq` on. */
function turn(seq: number, parentId: string | null, question: string) {
  const id = (offset: number) => `msg-${String(seq + offset)}`;
  return [
    { id: id(0), parentId, role: 'user', content: question },
    {
      id: id(1),
      parentId: id(0),
      role: 'assistant',
      content: 'Done.',
      toolCalls: [call('a'), call('b')],
    },
    { id: id(2), parentId: id(1), role: 'tool', toolCallId: 'a', content: 'ok' },
    { id: id(3), parentId: id(1), role: 'tool', toolCallId: 'b', content: 'ok' },
  ];
}

function serve(
  threads: Record<string, readonly Record<string, unknown>[]>,
  run: readonly Record<string, unknown>[] = [],
) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (isHistoryURL(url)) {
        const thread = /^\/threads\/([^/]+)\/messages/.exec(url)?.[1] ?? '';
        return Promise.resolve(messagesSnapshotResponse(threads[thread] ?? []));
      }
      if (init?.method === 'POST' && url.endsWith('/edit'))
        return Promise.resolve(sseResponse(run));
      return Promise.resolve(jsonResponse([]));
    }),
  );
}

const line = () => screen.findByRole('button', { name: /2 steps/ });
const expanded = async () => (await line()).getAttribute('aria-expanded');

describe("what closes a turn's opened line", () => {
  it('another thread, and it stays closed on the way back', async () => {
    serve({ 'conv-1': turn(1, null, 'first'), 'conv-2': turn(1, null, 'second') });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const chat = (thread: string) => (
      <QueryClientProvider client={client}>
        <ExternalStoreChat threadId={thread} />
      </QueryClientProvider>
    );
    const view = render(chat('conv-1'));
    fireEvent.click(await line());
    expect(await expanded()).toBe('true');

    for (const thread of ['conv-2', 'conv-1']) {
      view.rerender(chat(thread));
      await screen.findByText(thread === 'conv-1' ? 'first' : 'second');
      expect(await expanded()).toBe('false');
    }
  });

  it('a regenerate, even when the new answer reuses the call ids', async () => {
    serve(
      { 'conv-1': turn(1, null, 'first') },
      withTurnSeqs(
        [
          { type: 'RUN_STARTED', threadId: 'conv-1', runId: 'again' },
          ...['a', 'b'].flatMap((id) => [
            { type: 'TOOL_CALL_START', toolCallId: id, toolCallName: 'web_search' },
            { type: 'TOOL_CALL_END', toolCallId: id },
            { type: 'TOOL_CALL_RESULT', messageId: `r-${id}`, toolCallId: id, content: 'ok' },
          ]),
          { type: 'TEXT_MESSAGE_CONTENT', messageId: 'm', delta: 'Done again.' },
          {
            type: 'RUN_FINISHED',
            threadId: 'conv-1',
            runId: 'again',
            outcome: { type: 'success' },
          },
        ],
        1,
        6,
      ),
    );
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    fireEvent.click(await line());

    fireEvent.click(screen.getByRole('button', { name: 'Regenerate' }));
    await screen.findByText('Done again.');
    expect(await expanded()).toBe('false');
  });

  it('a move to another branch, both ways', async () => {
    serve({ 'conv-1': [...turn(1, null, 'first'), ...turn(5, null, 'rewritten')] });
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    await screen.findByText('rewritten');

    for (const [button, question] of [
      ['Previous branch', 'first'],
      ['Next branch', 'rewritten'],
    ] as const) {
      fireEvent.click(await line());
      expect(await expanded()).toBe('true');
      fireEvent.click(screen.getByRole('button', { name: button }));
      await screen.findByText(question);
      expect(await expanded()).toBe('false');
    }
  });
});
