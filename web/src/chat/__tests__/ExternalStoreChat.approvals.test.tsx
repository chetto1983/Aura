import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactElement } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import type { Approval } from '../../approvals/useApprovals';
import { ExternalStoreChat } from '../ExternalStoreChat';

function row(token: string, question: string): Approval {
  return {
    token,
    conversation_id: 'c-1',
    kind: 'clarification',
    question,
    options: ['Yes'],
    priority: 0,
  };
}

function json(value: unknown): Response {
  return new Response(JSON.stringify(value), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

function sseResponse(): Response {
  const frames = [
    { type: 'RUN_STARTED', threadId: 'c-1', runId: 'resume-1' },
    {
      type: 'RUN_FINISHED',
      threadId: 'c-1',
      runId: 'resume-1',
      outcome: { type: 'success' },
    },
  ];
  const wire = frames
    .map((frame) => `event: ${frame.type}\ndata: ${JSON.stringify(frame)}\n\n`)
    .join('');
  const encoder = new TextEncoder();
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(encoder.encode(wire));
      controller.close();
    },
  });
  return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
}

function historyResponse(messages: readonly unknown[]): Response {
  return json({ type: 'MESSAGES_SNAPSHOT', messages });
}

function conversationResponse(): Response {
  return json({
    ID: 'c-1',
    Title: 'Approval test',
    TitleSet: true,
    IdentityID: 'operator',
    Status: 'active',
    Model: 'test',
    TotalInputTokens: 0,
    TotalOutputTokens: 0,
    TotalCachedTokens: 0,
    TotalCostUSD: 0,
    CreatedAt: '2026-07-16T00:00:00Z',
    ReasoningEffort: 'auto',
  });
}

function approvalsFetch(
  initial: readonly Approval[],
  runRequests: RequestInit[],
  history: readonly unknown[] = [],
): ReturnType<typeof vi.fn> {
  let pending = [...initial];
  return vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
    const method = init?.method ?? 'GET';
    if (url === '/api/approvals' && method === 'GET') return Promise.resolve(json(pending));
    if (url.includes('/api/approvals/') && url.endsWith('/resolve') && method === 'POST') {
      const token = decodeURIComponent(url.split('/').at(-2) ?? '');
      const body = JSON.parse(init?.body as string) as { action: string };
      pending =
        body.action === 'cancel' ? [] : pending.filter((approval) => approval.token !== token);
      // Mirror the server's classifyResolve (Phase A): cancel terminates, a still-pending FIFO
      // pends, an emptied queue continues — so the gate re-drives exactly where the real one does.
      const outcome =
        body.action === 'cancel' ? 'terminated' : pending.length > 0 ? 'pending' : 'continue';
      return Promise.resolve(
        new Response(JSON.stringify({ outcome, remaining: pending.length }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      );
    }
    if (url === '/agent/run' && method === 'POST') {
      runRequests.push(init ?? {});
      return Promise.resolve(sseResponse());
    }
    if (url === '/threads/c-1/messages') return Promise.resolve(historyResponse(history));
    if (url.startsWith('/api/assets?')) return Promise.resolve(json([]));
    if (url === '/api/composer/skills') return Promise.resolve(json({ skills: [] }));
    if (url === '/api/composer/reasoning-capabilities') {
      return Promise.resolve(json({ levels: ['auto', 'off'], default: 'auto', detected: false }));
    }
    if (url === '/api/conversations/c-1') return Promise.resolve(conversationResponse());
    return Promise.resolve(json([]));
  });
}

function renderChat(ui: ReactElement) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
}

function first<T>(rows: readonly T[]): T {
  const value = rows[0];
  if (value === undefined) throw new Error('expected at least one row');
  return value;
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  localStorage.removeItem('aura.chat.reasoning.shown');
  vi.stubGlobal('CSS', { escape: (value: string) => value });
});

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.removeItem('aura.chat.reasoning.shown');
});

describe('ExternalStoreChat approval gate', () => {
  it.each([
    [
      'en',
      'Approval required',
      'Expired — auto-resolved.',
      'Answer the request above to continue.',
    ],
    [
      'it',
      'Approvazione richiesta',
      'Scaduta — risolta automaticamente.',
      'Rispondi alla richiesta qui sopra per continuare.',
    ],
  ] as const)(
    'renders the exact %s approval frame, terminal state, and accessible lock copy',
    async (language, frame, terminal, lock) => {
      await i18n.changeLanguage(language);
      const terminalRow: Approval = {
        ...row('expired', 'Old approval'),
        kind: 'approval',
        terminal: true,
      };
      const pendingRow: Approval = {
        ...row('pending', 'Current approval'),
        kind: 'approval',
        options: [{ label: 'Approve once', value: 'gateway_scope:once:board' }],
      };
      vi.stubGlobal('fetch', approvalsFetch([terminalRow, pendingRow], []));
      renderChat(<ExternalStoreChat threadId="c-1" />);

      expect(await screen.findAllByText(frame)).toHaveLength(2);
      expect(screen.getByText(terminal).textContent).toBe(terminal);
      const composer = await screen.findByTestId('chat-composer');
      const hintId = composer.getAttribute('aria-describedby');
      expect(composer.getAttribute('aria-disabled')).toBe('true');
      expect(hintId).not.toBeNull();
      expect(document.getElementById(hintId ?? '')?.textContent).toBe(lock);
    },
  );

  it('draws the cards inside the thread scroll, not between it and the composer', async () => {
    vi.stubGlobal('fetch', approvalsFetch([row('token-1', 'First decision')], []));
    renderChat(<ExternalStoreChat threadId="c-1" />);

    const cards = await screen.findByTestId('thread-approvals');
    const composer = await screen.findByTestId('chat-composer');
    const viewport = cards.parentElement?.closest('.overflow-y-auto');
    expect(viewport).not.toBeNull();
    expect(viewport?.contains(composer)).toBe(false);
    expect(composer.getAttribute('aria-disabled')).toBe('true');
  });

  it('renders ordered approvals before a locked composer and re-drives exactly once after the third answer', async () => {
    const pending = [
      row('token-1', 'First decision'),
      row('token-2', 'Second decision'),
      row('token-3', 'Third decision'),
    ];
    const runRequests: RequestInit[] = [];
    vi.stubGlobal('fetch', approvalsFetch(pending, runRequests));
    renderChat(<ExternalStoreChat threadId="c-1" />);

    const composer = await screen.findByTestId('chat-composer');
    const cards = await screen.findByTestId('thread-approvals');
    expect(cards.compareDocumentPosition(composer) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(composer.getAttribute('aria-disabled')).toBe('true');
    expect(screen.getByPlaceholderText('Ask Aura')).toHaveProperty('disabled', true);
    expect(screen.getByRole('button', { name: 'Add files' })).toHaveProperty('disabled', true);

    fireEvent.click(first(screen.getAllByRole('option', { name: 'Yes' })));
    fireEvent.click(first(screen.getAllByRole('button', { name: 'Answer' })));
    await waitFor(() => {
      expect(runRequests).toHaveLength(0);
    });
    await waitFor(() => {
      expect(
        document.activeElement
          ?.closest('[data-approval-token]')
          ?.getAttribute('data-approval-token'),
      ).toBe('token-2');
    });

    fireEvent.click(first(screen.getAllByRole('option', { name: 'Yes' })));
    fireEvent.click(first(screen.getAllByRole('button', { name: 'Answer' })));
    await waitFor(() => {
      expect(runRequests).toHaveLength(0);
    });
    await waitFor(() => {
      expect(
        document.activeElement
          ?.closest('[data-approval-token]')
          ?.getAttribute('data-approval-token'),
      ).toBe('token-3');
    });
    fireEvent.click(first(screen.getAllByRole('option', { name: 'Yes' })));
    fireEvent.click(first(screen.getAllByRole('button', { name: 'Answer' })));
    await waitFor(() => {
      expect(runRequests).toHaveLength(1);
    });
    expect(screen.getByPlaceholderText('Ask Aura')).toHaveProperty('disabled', false);
    await waitFor(() => {
      expect(document.activeElement).toBe(screen.getByPlaceholderText('Ask Aura'));
    });
  });

  it('cancels the approval queue without re-driving and restores composer focus', async () => {
    const runRequests: RequestInit[] = [];
    vi.stubGlobal(
      'fetch',
      approvalsFetch(
        [row('token-1', 'First decision'), row('token-2', 'Second decision')],
        runRequests,
      ),
    );
    renderChat(<ExternalStoreChat threadId="c-1" />);

    const composer = await screen.findByTestId('chat-composer');
    expect(composer.getAttribute('aria-disabled')).toBe('true');
    const cancelButtons = await screen.findAllByRole('button', { name: 'Cancel run' });
    fireEvent.click(first(cancelButtons));

    await waitFor(() => {
      expect(screen.getByPlaceholderText('Ask Aura')).toHaveProperty('disabled', false);
    });
    expect(runRequests).toHaveLength(0);
    await waitFor(() => {
      expect(document.activeElement).toBe(screen.getByPlaceholderText('Ask Aura'));
    });
  });

  it('escapes special approval tokens before focusing the next card', async () => {
    const nextToken = 'next"quoted/slash';
    const escape = vi.fn((value: string) => value.replaceAll('"', '\\"'));
    vi.stubGlobal('CSS', { escape });
    vi.stubGlobal(
      'fetch',
      approvalsFetch([row('first', 'First decision'), row(nextToken, 'Second decision')], []),
    );
    renderChat(<ExternalStoreChat threadId="c-1" />);

    fireEvent.click(first(await screen.findAllByRole('option', { name: 'Yes' })));
    fireEvent.click(first(screen.getAllByRole('button', { name: 'Answer' })));

    await waitFor(() => {
      expect(
        document.activeElement
          ?.closest('[data-approval-token]')
          ?.getAttribute('data-approval-token'),
      ).toBe(nextToken);
    });
    expect(escape).toHaveBeenCalledWith(nextToken);
  });

  it('focuses special approval tokens through the dataset fallback when CSS.escape is absent', async () => {
    const nextToken = 'next "quoted"/slash';
    vi.stubGlobal('CSS', undefined);
    vi.stubGlobal(
      'fetch',
      approvalsFetch([row('first', 'First decision'), row(nextToken, 'Second decision')], []),
    );
    renderChat(<ExternalStoreChat threadId="c-1" />);

    fireEvent.click(first(await screen.findAllByRole('option', { name: 'Yes' })));
    fireEvent.click(first(screen.getAllByRole('button', { name: 'Answer' })));

    await waitFor(() => {
      expect(
        document.activeElement
          ?.closest('[data-approval-token]')
          ?.getAttribute('data-approval-token'),
      ).toBe(nextToken);
    });
  });

  // Spec "Cards on every surface": a parked call's card renders its stored presentation, every
  // key in both languages, and the composer stays locked while it is pending.
  it.each([
    [
      'en',
      [
        'skill_manage',
        'Shell command',
        'Approve plugin install?',
        'Approve plugin removal?',
        'Approve cancelling a task not scheduled in this chat?',
      ],
    ],
    [
      'it',
      [
        'skill_manage',
        'Comando nella shell',
        "Approva l'installazione del plugin?",
        'Approva la rimozione del plugin?',
        "Approva l'annullamento di un'attività non pianificata in questa chat?",
      ],
    ],
  ] as const)(
    'renders every tool approval key in %s and locks the composer',
    async (language, lines) => {
      await i18n.changeLanguage(language);
      const parked = (key: string, params: Record<string, string>, call: string): Approval => ({
        ...row(`park-${call}`, 'Approve this call?'),
        kind: 'approval',
        options: [],
        priority: 80,
        presentation: { key, params },
        tool_call_id: call,
      });
      const plugin = {
        plugin: 'broker',
        source: 'github.com/acme/broker@1f2e',
        skills: '(1): analyze',
        connectors: '(0): none',
        digest: 'cd34',
      };
      vi.stubGlobal(
        'fetch',
        approvalsFetch(
          [
            parked(
              'approval.gateway.mutation',
              { tool: 'skill_manage', risk: 'destructive', args: 'action, name' },
              'g',
            ),
            parked(
              'approval.shell.command',
              { cwd: '/workspace', command: 'rm -rf build', digest: 'ab12' },
              's',
            ),
            parked(
              'approval.plugin.install',
              { ...plugin, skipped: '(0): none', mcp: 'enabled', notes: '(0): none' },
              'pi',
            ),
            parked('approval.plugin.remove', { ...plugin, data: 'kept' }, 'pr'),
            parked(
              'approval.task.cancel',
              {
                task: 'report',
                kind: 'agent_job',
                schedule: 'every day 07:00',
                next: 'none',
                payload: 'send the report',
                digest: 'aa77',
              },
              't',
            ),
          ],
          [],
        ),
      );
      renderChat(<ExternalStoreChat threadId="c-1" />);

      const cards = await screen.findByTestId('thread-approvals');
      // The five share a card: each shows what it approves once its line is open.
      const rows = await within(cards).findAllByRole('listitem');
      expect(rows).toHaveLength(lines.length);
      for (const [index, line] of lines.entries()) {
        const item = first(rows.slice(index));
        const toggle = first(within(item).getAllByRole('button'));
        if (toggle.getAttribute('aria-expanded') === 'false') fireEvent.click(toggle);
        expect(item.textContent).toContain(line);
        expect(item.textContent).not.toContain('Approve this call?');
      }
      const composer = await screen.findByTestId('chat-composer');
      expect(composer.getAttribute('aria-disabled')).toBe('true');
    },
  );

  // The operator's rejection is a refusal too (spec 2026-10-12): a decline marks the call the
  // tool approval parked Refused at once, before any reload, and it stops waiting. An accept
  // leaves its call as it was.
  it('a decline marks the parked call Refused at once, and an accept does not', async () => {
    const parkedCall = (id: string) => ({
      id,
      type: 'function',
      function: { name: 'board', arguments: `{"action":"delete","id":"${id}"}` },
      awaitingInput: true,
    });
    const approval = (token: string, call: string): Approval => ({
      ...row(token, `Approve board (risk=destructive)? ${call}`),
      kind: 'approval',
      tool_call_id: call,
    });
    const history = [
      { id: 'msg-0', role: 'user', content: 'delete both cards' },
      { id: 'msg-1', role: 'assistant', toolCalls: [parkedCall('a'), parkedCall('b')] },
    ];
    vi.stubGlobal(
      'fetch',
      approvalsFetch([approval('gate-a', 'a'), approval('gate-b', 'b')], [], history),
    );
    renderChat(<ExternalStoreChat threadId="c-1" />);

    // Each line takes an answer 600 ms after it opened by itself.
    const enabled = async (role: string, name: string) => {
      await waitFor(() => {
        expect(screen.getByRole<HTMLButtonElement>(role, { name }).disabled).toBe(false);
      });
      return screen.getByRole(role, { name });
    };
    fireEvent.click(await enabled('option', 'Yes'));
    fireEvent.click(await enabled('button', 'Answer'));
    await screen.findByText('1 of 2');
    fireEvent.click(await enabled('button', 'Decline'));

    // Each row: how many times it says Refused (the visible word and the sr-only status).
    await waitFor(() => {
      expect(
        screen.getAllByTestId('tool-row').map((r) => within(r).queryAllByText('Refused').length),
      ).toEqual([0, 2]);
    });
  });

  // The server's order is arbitrary for calls made together; the history knows Aura's.
  it('lists the approvals in the order of the calls, once the history says it', async () => {
    const call = (id: string) => ({
      id,
      type: 'function',
      function: { name: 'board', arguments: '{}' },
      awaitingInput: true,
    });
    const parked = (token: string, id: string): Approval => ({
      ...row(token, `Approve ${id}?`),
      kind: 'approval',
      tool_call_id: id,
    });
    const history = [{ id: 'm', role: 'assistant', toolCalls: ['a', 'b', 'c'].map(call) }];
    vi.stubGlobal(
      'fetch',
      approvalsFetch([parked('gc', 'c'), parked('ga', 'a'), parked('gb', 'b')], [], history),
    );
    renderChat(<ExternalStoreChat threadId="c-1" />);
    expect(await screen.findByText('Approve a?')).toBeTruthy();
    const rows = screen.getAllByRole('listitem');
    expect(rows.map((item) => item.dataset.approvalToken)).toEqual(['ga', undefined, undefined]);
    fireEvent.click(first(within(first(rows.slice(2))).getAllByRole('button')));
    expect(screen.getByText('Approve c?')).toBeTruthy();
  });

  /** Holds every resolve's reply until it is let go. */
  function heldReplies(answers: ReturnType<typeof vi.fn>) {
    let letGo: () => void = () => undefined;
    const fetchStub = vi.fn(async (input: string, init?: RequestInit) => {
      const response = await (answers as unknown as typeof fetch)(input, init);
      if (init?.method === 'POST' && input.endsWith('/resolve')) {
        await new Promise<void>((resolve) => {
          letGo = resolve;
        });
      }
      return response;
    });
    vi.stubGlobal('fetch', fetchStub);
    return () => {
      act(() => {
        letGo();
      });
    };
  }

  function renderThread() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const thread = (id: string) => (
      <QueryClientProvider client={client}>
        <ExternalStoreChat threadId={id} />
      </QueryClientProvider>
    );
    const { rerender } = render(thread('c-1'));
    return {
      open: (id: string) => {
        rerender(thread(id));
      },
      poll: () => act(() => client.refetchQueries({ queryKey: ['approvals'] })),
    };
  }

  async function declineOnly(answers: ReturnType<typeof vi.fn>) {
    const decline = await screen.findByRole<HTMLButtonElement>('button', { name: 'Decline' });
    await waitFor(() => {
      expect(decline.disabled).toBe(false);
    });
    fireEvent.click(decline);
    await waitFor(() => {
      expect(answers).toHaveBeenCalledWith('/api/approvals/gate/resolve', expect.anything());
    });
  }

  // A poll between the decision and its reply takes the card away; the run must still resume.
  it('resumes the run when a poll drops the last approval before its reply comes back', async () => {
    const runRequests: RequestInit[] = [];
    const answers = approvalsFetch(
      [{ ...row('gate', 'Approve it?'), kind: 'approval' }],
      runRequests,
    );
    const letGo = heldReplies(answers);
    const { poll } = renderThread();
    await declineOnly(answers);
    await poll();
    await waitFor(() => {
      expect(screen.queryByText('Approve it?')).toBeNull();
    });
    expect(runRequests).toHaveLength(0);
    letGo();
    await waitFor(() => {
      expect(runRequests).toHaveLength(1);
    });
  });

  // Call ids repeat across threads: a late reply must not mark another thread's call.
  it('a reply that comes back after a thread switch marks and resumes nothing there', async () => {
    const call = { id: 'a', type: 'function', function: { name: 'board', arguments: '{}' } };
    const history = [{ id: 'm', role: 'assistant', toolCalls: [call] }];
    const runRequests: RequestInit[] = [];
    const base = approvalsFetch(
      [{ ...row('gate', 'Approve it?'), kind: 'approval', tool_call_id: 'a' }],
      runRequests,
      history,
    ) as unknown as typeof fetch;
    const answers = vi.fn((input: string, init?: RequestInit) =>
      input === '/threads/c-2/messages'
        ? Promise.resolve(historyResponse(history))
        : base(input, init),
    );
    const letGo = heldReplies(answers);
    const { open } = renderThread();
    await declineOnly(answers);
    open('c-2');
    expect(screen.queryByText('Approve it?')).toBeNull();
    await waitFor(() => {
      expect(answers).toHaveBeenCalledWith('/threads/c-2/messages', expect.anything());
    });
    expect(await screen.findByTestId('tool-row')).toBeTruthy();
    letGo();
    await waitFor(() => {
      expect(screen.getByTestId('thread-approvals').textContent).toBe('Declined.');
    });
    expect(screen.queryByText('Refused')).toBeNull();
    expect(runRequests).toHaveLength(0);
  });
});
