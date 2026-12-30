import { vi } from 'vitest';
import type { ReactElement } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { Approval } from '../../approvals/useApprovals';

// The chat of thread c-1 with approvals waiting, over a scripted server.

export function row(token: string, question: string): Approval {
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

export function historyResponse(messages: readonly unknown[]): Response {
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

export function approvalsFetch(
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
    if (url === '/threads/c-1/messages?from=1') return Promise.resolve(historyResponse(history));
    if (url.startsWith('/api/assets?')) return Promise.resolve(json([]));
    if (url === '/api/composer/skills') return Promise.resolve(json({ skills: [] }));
    if (url === '/api/composer/reasoning-capabilities') {
      return Promise.resolve(json({ levels: ['auto', 'off'], default: 'auto', detected: false }));
    }
    if (url === '/api/conversations/c-1') return Promise.resolve(conversationResponse());
    return Promise.resolve(json([]));
  });
}

export function renderChat(ui: ReactElement) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
}

export function first<T>(rows: readonly T[]): T {
  const value = rows[0];
  if (value === undefined) throw new Error('expected at least one row');
  return value;
}
