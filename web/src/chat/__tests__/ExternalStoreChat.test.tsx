import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useState } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import '../../i18n/i18n'; // side-effect: initialise i18next so t() resolves keys
import { ExternalStoreChat } from '../ExternalStoreChat';
import { ACTIVITY_KEY } from '../../activity/activityApi';
import { CONVERSATION_KEY, CONVERSATIONS_KEY } from '../../conversations/useConversations';
import type { Approval } from '../../approvals/useApprovals';
import type { RunUsageEvent } from '../runUsage';
import {
  isHistoryURL,
  jsonResponse,
  messagesSnapshotResponse,
  renderChat,
  renderChatWithClient,
  sendPrompt,
  sseResponse,
  withTurnSeqs,
} from './chatTestHarness';

function usageEvents(spy: { mock: { calls: unknown[][] } }): RunUsageEvent[] {
  return spy.mock.calls.map((call) => call[0] as RunUsageEvent);
}

function expectExactlyOneSettlement(events: readonly RunUsageEvent[], runId: number): void {
  expect(events.filter((event) => event.runId === runId && event.phase === 'settled')).toHaveLength(
    1,
  );
}

function usageFrames(messageId: string, text: string, promptTokens: number) {
  return [
    { type: 'RUN_STARTED', threadId: 'conv-1', runId: `run-${String(promptTokens)}` },
    { type: 'TEXT_MESSAGE_START', messageId },
    { type: 'TEXT_MESSAGE_CONTENT', messageId, delta: text },
    { type: 'TEXT_MESSAGE_END', messageId },
    {
      type: 'STATE_DELTA',
      delta: [{ op: 'replace', path: '/prompt_tokens', value: promptTokens }],
    },
    {
      type: 'RUN_FINISHED',
      threadId: 'conv-1',
      runId: `run-${String(promptTokens)}`,
      outcome: { type: 'success' },
    },
  ];
}

function stubCompletedTurn() {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        isHistoryURL(url)
          ? messagesSnapshotResponse([])
          : sseResponse([
              { type: 'RUN_STARTED', threadId: 'conv-1', runId: 'run-1' },
              { type: 'TEXT_MESSAGE_START', messageId: 'msg-1' },
              { type: 'TEXT_MESSAGE_CONTENT', messageId: 'msg-1', delta: 'Done.' },
              { type: 'TEXT_MESSAGE_END', messageId: 'msg-1' },
              {
                type: 'STATE_DELTA',
                delta: [{ op: 'replace', path: '/prompt_tokens', value: 42 }],
              },
              {
                type: 'RUN_FINISHED',
                threadId: 'conv-1',
                runId: 'run-1',
                outcome: { type: 'success' },
              },
            ]),
      ),
    ),
  );
}

describe('ExternalStoreChat (CHAT-01)', () => {
  beforeEach(() => {
    localStorage.removeItem('aura.chat.reasoning.shown');
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    localStorage.removeItem('aura.chat.reasoning.shown');
  });

  it('shows an empty chat as the composer alone', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(messagesSnapshotResponse([]))),
    );
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    expect(screen.queryByRole('group', { name: 'Suggestions' })).toBeNull();
    expect(screen.queryByRole('heading')).toBeNull();
    expect(screen.getByPlaceholderText('Ask Aura')).toBeTruthy();
  });

  it('rehydrates persisted messages when an existing conversation opens', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        messagesSnapshotResponse([
          { id: 'msg-2', role: 'user', content: 'persisted prompt' },
          { id: 'msg-3', role: 'assistant', content: 'persisted answer' },
        ]),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    renderChat(<ExternalStoreChat threadId="conv-1" />);

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/threads/conv-1/messages?from=1',
        expect.objectContaining({ method: 'GET', credentials: 'same-origin' }),
      );
    });
    expect(await screen.findByText('persisted prompt')).toBeTruthy();
    expect(screen.getByText('persisted answer')).toBeTruthy();
  });

  it('streams an assistant answer with reasoning drawer + tool card over /agent/run', async () => {
    const fetchMock = vi.fn((url: string) => {
      if (isHistoryURL(url)) return Promise.resolve(messagesSnapshotResponse([]));
      return Promise.resolve(
        sseResponse([
          { type: 'RUN_STARTED', threadId: 'conv-1', runId: 'run-1' },
          { type: 'REASONING_START', messageId: 'rsn-1' },
          { type: 'REASONING_MESSAGE_CONTENT', messageId: 'rsn-1', delta: 'let me think' },
          { type: 'REASONING_END', messageId: 'rsn-1' },
          { type: 'TOOL_CALL_START', toolCallId: 'call-1', toolCallName: 'web_search' },
          { type: 'TOOL_CALL_ARGS', toolCallId: 'call-1', delta: '{"q":"meteo"}' },
          { type: 'TOOL_CALL_END', toolCallId: 'call-1' },
          { type: 'TOOL_CALL_RESULT', toolCallId: 'call-1', content: 'sunny 25C' },
          { type: 'TEXT_MESSAGE_START', messageId: 'msg-1' },
          { type: 'TEXT_MESSAGE_CONTENT', messageId: 'msg-1', delta: 'It is sunny.' },
          { type: 'TEXT_MESSAGE_END', messageId: 'msg-1' },
          {
            type: 'STATE_DELTA',
            delta: [
              { op: 'replace', path: '/prompt_tokens', value: 120 },
              { op: 'replace', path: '/cost_usd', value: 0.001 },
            ],
          },
          {
            type: 'RUN_FINISHED',
            threadId: 'conv-1',
            runId: 'run-1',
            outcome: { type: 'success' },
          },
        ]),
      );
    });
    vi.stubGlobal('fetch', fetchMock);

    const usageSpy = vi.fn();
    const { container } = renderChat(<ExternalStoreChat threadId="conv-1" onUsage={usageSpy} />);
    sendPrompt('weather?');

    // The assistant text renders (markdown).
    await waitFor(() => {
      expect(screen.getByText('It is sunny.')).toBeTruthy();
    });
    const proseBlocks = Array.from(container.querySelectorAll('.text-base.leading-relaxed'));
    expect(proseBlocks.some((el) => el.textContent?.includes('weather?'))).toBe(true);
    expect(proseBlocks.some((el) => el.textContent?.includes('It is sunny.'))).toBe(true);

    // POST went to /agent/run with the AG-UI body.
    expect(fetchMock.mock.calls.some((call) => call[0] === '/agent/run')).toBe(true);

    // The turn's reasoning and its call are one line of work, closed until opened.
    fireEvent.click(screen.getByRole('button', { name: /1 step/ }));

    // Fresh storage keeps reasoning collapsed until the disclosure is opened.
    const reasoningToggle = screen.getByRole('button', { name: 'Reasoning' });
    const reasoningText = screen.getByText('let me think');
    expect(reasoningToggle.getAttribute('aria-expanded')).toBe('false');
    expect(reasoningText.hidden).toBe(true);
    fireEvent.click(reasoningToggle);
    expect(reasoningToggle.getAttribute('aria-expanded')).toBe('true');
    expect(reasoningText.hidden).toBe(false);

    // Compact tool row: the tool in words, collapsed by default; expanding the
    // row reveals the Request/Result panel with the raw blob (spec §3.5).
    const toolButton = screen.getByRole('button', { name: /Web search/ });
    expect(
      toolButton.compareDocumentPosition(screen.getByText('It is sunny.')) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(screen.getByTestId('tool-body').hidden).toBe(true);
    fireEvent.click(toolButton);
    expect(screen.getByTestId('tool-body').hidden).toBe(false);
    expect(screen.getByText('sunny 25C')).toBeTruthy();

    // Usage flowed to the footer seam (25-04).
    await waitFor(() => {
      expect(usageSpy).toHaveBeenCalled();
    });
    const events = usageEvents(usageSpy);
    const runId = events.find((event) => event.phase === 'running')?.runId;
    if (runId === undefined) throw new Error('expected a started usage run');
    expect(events.find((event) => event.runId === runId && event.phase === 'running')?.usage).toBe(
      undefined,
    );
    expectExactlyOneSettlement(events, runId);
    expect(
      events.find((event) => event.runId === runId && event.phase === 'settled')?.usage,
    ).toMatchObject({ promptTokens: 120 });
  });

  it('routes a tool turn carrying an aura.display payload through the DisplayRouter (DISP-02)', async () => {
    const fetchMock = vi.fn((url: string) => {
      if (isHistoryURL(url)) return Promise.resolve(messagesSnapshotResponse([]));
      return Promise.resolve(
        sseResponse([
          { type: 'RUN_STARTED', threadId: 'conv-1', runId: 'run-1' },
          { type: 'TOOL_CALL_START', toolCallId: 'call-1', toolCallName: 'web_search' },
          { type: 'TOOL_CALL_ARGS', toolCallId: 'call-1', delta: '{"q":"meteo"}' },
          { type: 'TOOL_CALL_END', toolCallId: 'call-1' },
          { type: 'TOOL_CALL_RESULT', toolCallId: 'call-1', content: '[1] Forecast' },
          // The backend emits the typed display on completion (D-15 progressive swap).
          {
            type: 'CUSTOM',
            name: 'aura.display',
            value: {
              type: 'web_result',
              tool_call_id: 'call-1',
              title: 'meteo',
              web_results: [{ title: 'Forecast', url: 'https://example.com', snippet: 'sunny' }],
            },
          },
          { type: 'TEXT_MESSAGE_START', messageId: 'msg-1' },
          { type: 'TEXT_MESSAGE_CONTENT', messageId: 'msg-1', delta: 'It is sunny.' },
          { type: 'TEXT_MESSAGE_END', messageId: 'msg-1' },
          {
            type: 'RUN_FINISHED',
            threadId: 'conv-1',
            runId: 'run-1',
            outcome: { type: 'success' },
          },
        ]),
      );
    });
    vi.stubGlobal('fetch', fetchMock);

    const { container } = renderChat(<ExternalStoreChat threadId="conv-1" />);
    sendPrompt('weather?');

    // 26-05 wired the web_result case: the aura.display payload now routes through
    // the DisplayRouter to the rich WebResultDisplay (not the raw fallback). The
    // typed card renders the result snippet + the "Web results" label alongside the
    // assistant answer (the typed display upgrades the tool turn in place, D-15).
    await waitFor(() => {
      expect(screen.getByText('It is sunny.')).toBeTruthy();
    });
    expect(screen.getByText('sunny')).toBeTruthy();
    expect(screen.getByText('Web results')).toBeTruthy();
    expect(screen.getByText('Forecast')).toBeTruthy();
    expect(screen.getByText('Web results').closest('[data-message-prose]')).toBeNull();
    expect(screen.getByText('Web results').closest('[data-message-content]')).not.toBeNull();
    expect(container.querySelectorAll('[data-message-prose]')).toHaveLength(1);
  });

  it('creates a thread id before the first send when no conversation is active', async () => {
    const runBodies: unknown[] = [];
    let resolveRun: ((response: Response) => void) | undefined;
    const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
      if (init?.body !== undefined) {
        if (typeof init.body !== 'string') throw new Error('expected JSON request body');
        runBodies.push(JSON.parse(init.body) as unknown);
        return new Promise<Response>((resolve) => {
          resolveRun = resolve;
        });
      }
      return Promise.resolve(jsonResponse([]));
    });
    vi.stubGlobal('fetch', fetchMock);
    const ensureThread = vi.fn<(text: string) => Promise<string>>(() =>
      Promise.resolve('conv-created'),
    );
    const onUsage = vi.fn();
    function FirstSendHost() {
      const [threadId, setThreadId] = useState('');
      return (
        <>
          <span data-testid="active-thread">{threadId}</span>
          <ExternalStoreChat
            threadId={threadId}
            onEnsureThread={async (text) => {
              const created = await ensureThread(text);
              setThreadId(created);
              return created;
            }}
            onUsage={onUsage}
          />
        </>
      );
    }

    renderChat(<FirstSendHost />);
    sendPrompt('ciao');
    await waitFor(() => {
      expect(screen.getByTestId('active-thread').textContent).toBe('conv-created');
    });
    await act(async () => {
      resolveRun?.(
        sseResponse([
          { type: 'RUN_STARTED', threadId: 'conv-created', runId: 'run-1' },
          { type: 'TEXT_MESSAGE_START', messageId: 'msg-1' },
          { type: 'TEXT_MESSAGE_CONTENT', messageId: 'msg-1', delta: 'Ciao.' },
          { type: 'TEXT_MESSAGE_END', messageId: 'msg-1' },
          {
            type: 'RUN_FINISHED',
            threadId: 'conv-created',
            runId: 'run-1',
            outcome: { type: 'success' },
          },
        ]),
      );
      await Promise.resolve();
    });

    await waitFor(() => {
      expect(screen.getByText('Ciao.')).toBeTruthy();
    });
    expect(ensureThread).toHaveBeenCalledWith('ciao');
    expect(runBodies[0]).toMatchObject({ threadId: 'conv-created' });
    const runId = usageEvents(onUsage).find((event) => event.phase === 'running')?.runId;
    if (runId === undefined) throw new Error('expected a started usage run');
    expectExactlyOneSettlement(usageEvents(onUsage), runId);
  });

  // AC-5: once a turn completes (RUN_FINISHED → onNew finally), the conversation
  // React-Query read is invalidated so the persisted Session totals refresh.
  it('invalidates the conversation query key when a turn completes', async () => {
    stubCompletedTurn();

    const { client } = renderChatWithClient(<ExternalStoreChat threadId="conv-1" />);
    const invalidateSpy = vi.spyOn(client, 'invalidateQueries');
    sendPrompt('any task');

    await waitFor(() => {
      expect(screen.getByText('Done.')).toBeTruthy();
    });

    // The conversation aggregate read for THIS thread is invalidated once the
    // turn settles (the persisted Session seed refreshes).
    await waitFor(() => {
      const invalidatedConversation = invalidateSpy.mock.calls.some(
        (call) =>
          Array.isArray((call[0] as { queryKey?: unknown[] } | undefined)?.queryKey) &&
          (call[0] as { queryKey: unknown[] }).queryKey[0] === CONVERSATION_KEY &&
          (call[0] as { queryKey: unknown[] }).queryKey[1] === 'conv-1',
      );
      expect(invalidatedConversation).toBe(true);
    });
  });

  // A card the person approved runs its tool when the run resumes, so the run's end is when its
  // failure is known: the panel refreshes then, not at its next 60 s poll. The answer also moves its
  // chat to the top of the list.
  it('invalidates the Activity panel and the list of chats when a turn completes', async () => {
    stubCompletedTurn();

    const { client } = renderChatWithClient(<ExternalStoreChat threadId="conv-1" />);
    const invalidateSpy = vi.spyOn(client, 'invalidateQueries');
    sendPrompt('any task');

    await waitFor(() => {
      expect(screen.getByText('Done.')).toBeTruthy();
    });
    await waitFor(() => {
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: [ACTIVITY_KEY] });
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: [CONVERSATIONS_KEY] });
    });
  });

  it('starts fresh usage for send, edit, and reload and settles each stream once', async () => {
    let streamCount = 0;
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (isHistoryURL(url)) return Promise.resolve(messagesSnapshotResponse([]));
      if (init?.method === 'POST' && (url === '/agent/run' || url.includes('/edit'))) {
        streamCount += 1;
        // Send U1=1/A1=2, edit U1'=3/A=4, regenerate placeholder 5/A''=6.
        return Promise.resolve(
          sseResponse(
            withTurnSeqs(
              usageFrames(
                `message-${String(streamCount)}`,
                `answer ${String(streamCount)}`,
                10 * streamCount,
              ),
              2 * streamCount - 1,
              2 * streamCount,
            ),
          ),
        );
      }
      return Promise.resolve(jsonResponse([]));
    });
    vi.stubGlobal('fetch', fetchMock);
    const onUsage = vi.fn();
    renderChat(<ExternalStoreChat threadId="conv-1" onUsage={onUsage} />);

    sendPrompt('first question');
    await screen.findByText('answer 1');
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
    fireEvent.input(await screen.findByRole('textbox', { name: 'Edit message' }), {
      target: { value: 'edited question' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save and re-run' }));
    await screen.findByText('answer 2');
    fireEvent.click(screen.getByRole('button', { name: 'Regenerate' }));
    await screen.findByText('answer 3');

    const events = usageEvents(onUsage);
    const settled = events.filter((event) => event.phase === 'settled');
    expect(settled.map((event) => event.usage?.promptTokens)).toEqual([10, 20, 30]);
    expect(new Set(settled.map((event) => event.runId)).size).toBe(3);
    for (const event of settled) {
      expectExactlyOneSettlement(events, event.runId);
      expect(events.find((candidate) => candidate.runId === event.runId)?.usage).toBeUndefined();
    }
  });

  it('shows non-Abort stream failure and still settles the started run', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (isHistoryURL(url)) return Promise.resolve(messagesSnapshotResponse([]));
        if (url === '/agent/run') return Promise.reject(new Error('offline'));
        return Promise.resolve(jsonResponse([]));
      }),
    );
    const onUsage = vi.fn();
    renderChat(<ExternalStoreChat threadId="conv-1" onUsage={onUsage} />);
    sendPrompt('fail');

    expect(
      await screen.findByText(
        'The response stopped unexpectedly. See above what was already done before you retry the last message.',
      ),
    ).toBeTruthy();
    const runId = usageEvents(onUsage).find((event) => event.phase === 'running')?.runId;
    if (runId === undefined) throw new Error('expected a started usage run');
    expectExactlyOneSettlement(usageEvents(onUsage), runId);
  });

  it('settles an approval-resume stream once with its own usage', async () => {
    const approval: Approval = {
      token: 'resume-token',
      conversation_id: 'conv-1',
      kind: 'clarification',
      question: 'Continue?',
      options: ['Yes'],
      priority: 0,
    };
    let pending = true;
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (isHistoryURL(url)) return Promise.resolve(messagesSnapshotResponse([]));
        if (url.startsWith('/api/approvals') && init?.method !== 'POST') {
          return Promise.resolve(jsonResponse(pending ? [approval] : []));
        }
        if (url.includes('/resolve') && init?.method === 'POST') {
          pending = false;
          // 200 + ResolveDirective (Phase A): 'continue' keeps the re-drive this test asserts.
          return Promise.resolve(
            new Response(JSON.stringify({ outcome: 'continue', remaining: 0 }), {
              status: 200,
              headers: { 'Content-Type': 'application/json' },
            }),
          );
        }
        if (url === '/agent/run' && init?.method === 'POST') {
          return Promise.resolve(sseResponse(usageFrames('resumed', 'resumed answer', 77)));
        }
        return Promise.resolve(jsonResponse([]));
      }),
    );
    const onUsage = vi.fn();
    renderChat(<ExternalStoreChat threadId="conv-1" onUsage={onUsage} />);

    fireEvent.click(await screen.findByRole('option', { name: 'Yes' }));
    fireEvent.click(screen.getByRole('button', { name: 'Answer' }));
    await waitFor(() => {
      expect(usageEvents(onUsage).some((event) => event.phase === 'settled')).toBe(true);
    });
    const settled = usageEvents(onUsage).filter((event) => event.phase === 'settled');
    expect(settled).toHaveLength(1);
    expect(settled[0]?.usage?.promptTokens).toBe(77);
  });

  it('clears lifecycle usage when the thread id changes', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(messagesSnapshotResponse([]))),
    );
    const onUsage = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { rerender } = render(
      <QueryClientProvider client={client}>
        <ExternalStoreChat threadId="conv-1" onUsage={onUsage} />
      </QueryClientProvider>,
    );
    await waitFor(() => {
      expect(usageEvents(onUsage).at(-1)).toMatchObject({ phase: 'idle', usage: undefined });
    });
    onUsage.mockClear();

    rerender(
      <QueryClientProvider client={client}>
        <ExternalStoreChat threadId="conv-2" onUsage={onUsage} />
      </QueryClientProvider>,
    );
    await waitFor(() => {
      expect(usageEvents(onUsage)).toEqual([{ runId: 0, phase: 'idle', usage: undefined }]);
    });
  });
});
