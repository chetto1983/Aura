import { expect, vi } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import type { Approval } from '../../approvals/useApprovals';
import { approvalsFetch, historyResponse, row } from './approvalChatHarness';
import { jsonResponse } from './chatTestHarness';

// The chat of thread c-1 over a server whose answers to an approval, a run and a Stop are scripted.

export const STOP = '/api/conversations/c-1/stop';
export const stopName = () => i18n.t('chat.composer.stopAria');

export function deferred<T>() {
  let settle: (value: T) => void = () => undefined;
  let fail: (error: Error) => void = () => undefined;
  const promise = new Promise<T>((resolve, reject) => {
    settle = resolve;
    fail = reject;
  });
  return { promise, settle, fail };
}

export const asked = { id: 'msg-1', role: 'user', content: 'Send it' };
export const STOPPED = 'Stopped on the server.';
export const stopped = () => new Response('{"status":"stopped"}', { status: 202 });
export const refused = (status: number) => () => new Response('conversation busy', { status });

/** A run that has started and goes on until the page lets it go. */
export function openRun(init?: RequestInit): Response {
  const started = { type: 'RUN_STARTED', threadId: 'c-1', runId: 'run-7' };
  const frame = `event: RUN_STARTED\nid: 1\ndata: ${JSON.stringify(started)}\n\n`;
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(new TextEncoder().encode(frame));
      init?.signal?.addEventListener('abort', () => {
        controller.error(new DOMException('aborted', 'AbortError'));
      });
    },
  });
  return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
}

/** A request nobody answers before the page gives it up. */
export const silent = (init?: RequestInit) =>
  new Promise<Response>((_, reject) => {
    init?.signal?.addEventListener('abort', () => {
      reject(new DOMException('aborted', 'AbortError'));
    });
  });

interface Script {
  readonly rows?: readonly Approval[];
  /** Holds the reply to each answer. */
  readonly reply?: () => Promise<void>;
  readonly run?: (init?: RequestInit) => Response | Promise<Response>;
  /** The answers to Stop, in order; the last one is repeated. */
  readonly stops?: readonly (() => Response | Promise<Response>)[];
  readonly cancel?: () => Response;
  /** c-1 has a live run: until a Stop, or whatever the Stops get. */
  readonly live?: boolean | 'always';
  /** The server's verdict on every answer, instead of the one the open approvals make. */
  readonly outcome?: string | ((answers: number) => string);
  /** The approvals cannot be read again after an answer. */
  readonly unlisted?: boolean;
  /** The thread's history from the first run on. */
  readonly after?: () => Response | Promise<Response>;
}

export function serve({
  rows = [row('token-1', 'First decision')],
  reply,
  run,
  stops = [stopped],
  cancel = stopped,
  live = false,
  outcome,
  unlisted = false,
  after,
}: Script) {
  const posted: string[] = [];
  const stopRequests: RequestInit[] = [];
  const base = approvalsFetch(rows, [], [asked]) as unknown as typeof fetch;
  const server = vi.fn(async (input: string, init?: RequestInit): Promise<Response> => {
    if (init?.method === 'POST') posted.push(input);
    if (input.endsWith('/resolve')) {
      await reply?.();
      posted.push('replied');
      const directive = await base(input, init);
      if (outcome === undefined) return directive;
      const answers = posted.filter((url) => url === 'replied').length;
      const said = typeof outcome === 'string' ? outcome : outcome(answers);
      return jsonResponse({ outcome: said, remaining: said === 'pending' ? 1 : 0 });
    }
    if (input.endsWith('/stop')) {
      stopRequests.push(init ?? {});
      const next = stops[stopRequests.length - 1] ?? stops.at(-1);
      return next === undefined ? stopped() : next();
    }
    if (input === '/agent/run' && run !== undefined) return run(init);
    if (input.startsWith('/agent/runs/')) {
      return input.endsWith('/cancel') ? cancel() : openRun(init);
    }
    if (input === '/threads/c-1/messages?from=1' && stopRequests.length > 0) {
      return historyResponse([asked, { id: 'msg-2', role: 'assistant', content: STOPPED }]);
    }
    if (
      input === '/threads/c-1/messages?from=1' &&
      after !== undefined &&
      posted.includes('/agent/run')
    ) {
      return after();
    }
    if (input === '/api/approvals' && unlisted && posted.includes('replied')) {
      return new Response(null, { status: 500 });
    }
    if (
      input === '/api/conversations/c-1' &&
      live !== false &&
      (live === 'always' || stopRequests.length === 0)
    ) {
      const conversation = (await (await base(input, init)).json()) as object;
      return jsonResponse({ ...conversation, live_run_id: 'run-7' });
    }
    return base(input, init);
  });
  vi.stubGlobal('fetch', server);
  return { posted, stopRequests };
}

export const stopButton = () =>
  screen.findByRole<HTMLButtonElement>('button', { name: stopName() });
export const composer = () => screen.getByPlaceholderText<HTMLTextAreaElement>('Ask Aura');
export const settle = (ms = 60) => new Promise((resolve) => setTimeout(resolve, ms));

export async function press(role: string, name: string) {
  await waitFor(() => {
    expect(screen.getByRole<HTMLButtonElement>(role, { name }).disabled).toBe(false);
  });
  fireEvent.click(screen.getByRole(role, { name }));
}

export async function answer() {
  await press('option', 'Yes');
  await press('button', i18n.t('approval.card.answer'));
}
