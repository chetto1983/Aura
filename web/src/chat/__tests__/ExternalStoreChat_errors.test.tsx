import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import '../../i18n/i18n'; // side-effect: initialise i18next so t() resolves keys
import { ExternalStoreChat } from '../ExternalStoreChat';
import { readUnsent } from '../unsentText';
import {
  isHistoryURL,
  jsonResponse,
  messagesSnapshotResponse,
  renderChat,
  sendPrompt,
  sseBody,
  sseResponse,
} from './chatTestHarness';

// The chat lane's ERROR slot (MessagePrimitive.Error). Split out of ExternalStoreChat.test.tsx
// when CRED-05's refusal took that file past the 600-LOC cap. Both cases share one render
// target and must read DIFFERENTLY: a turn that failed upstream and a turn refused for want of
// credit are different facts, and the second one names who to ask.

describe('ExternalStoreChat — the error slot', () => {
  afterEach(() => {
    localStorage.clear();
    vi.unstubAllGlobals();
  });

  it('surfaces an incomplete turn when the stream errors', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          isHistoryURL(url)
            ? messagesSnapshotResponse([])
            : sseResponse([
                { type: 'RUN_STARTED', threadId: 'conv-1', runId: 'run-1' },
                { type: 'RUN_ERROR', message: 'upstream 5xx' },
              ]),
        ),
      ),
    );
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    sendPrompt('boom');
    // The reducer routes RUN_ERROR into an error text part rendered as markdown.
    await waitFor(() => {
      expect(screen.getByText('upstream 5xx')).toBeTruthy();
    });
    // The error slot itself carries the GENERIC copy: this turn failed upstream, it did not
    // run out of credit, and the two must not read the same.
    const alert = screen.getByRole('alert');
    expect(alert.textContent).toBe('Something went wrong with this turn. Try again.');
    expect(alert.className).toContain('text-danger');
    // The server has the message: the turn failed, not the send.
    expect(readUnsent('conv-1')).toBe('');
  });

  // Operator, 2026-12-24: a text that was not sent must not be lost. The composer is empty by now,
  // and the bubble is gone with the page.
  const serve = (run: (init?: RequestInit) => Promise<Response>) => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) =>
        url === '/agent/run' ? run(init) : Promise.resolve(messagesSnapshotResponse([])),
      ),
    );
  };

  it('gives the text back when the server refuses it', async () => {
    serve(() => Promise.resolve(new Response('', { status: 502 })));
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    sendPrompt('a long message');
    await waitFor(() => {
      expect(readUnsent('conv-1')).toBe('a long message');
    });
  });

  it('gives it back to its conversation when the page is left with no signal', async () => {
    const post = vi.fn(() => Promise.reject(new TypeError('offline')));
    serve(post);
    const view = renderChat(<ExternalStoreChat threadId="conv-1" />);
    sendPrompt('a long message');
    await waitFor(() => {
      expect(post).toHaveBeenCalled();
    });
    await act(async () => Promise.resolve());
    view.unmount();
    await waitFor(() => {
      expect(readUnsent('conv-1')).toBe('a long message');
    });
  });

  it('does not give back a message that was on its way when the page was left', async () => {
    let left = false;
    const post = vi.fn(
      (init?: RequestInit) =>
        new Promise<Response>((_, reject) => {
          init?.signal?.addEventListener('abort', () => {
            left = true;
            reject(new DOMException('left', 'AbortError'));
          });
        }),
    );
    serve(post);
    const view = renderChat(<ExternalStoreChat threadId="conv-1" />);
    sendPrompt('a long message');
    await waitFor(() => {
      expect(post).toHaveBeenCalled();
    });
    view.unmount();
    await waitFor(() => {
      expect(left).toBe(true);
    });
    await act(async () => Promise.resolve());
    expect(readUnsent('conv-1')).toBe('');
  });

  // "Try again" would make the calls twice: a mail sent before the failure would leave again.
  it.each([
    ['its calls have run', true],
    ['nothing ran', false],
  ])('says what to do about a turn that failed when %s', async (_name, ran) => {
    const call = [
      { type: 'TOOL_CALL_START', toolCallId: 'm', toolCallName: 'mail__send_message' },
      { type: 'TOOL_CALL_END', toolCallId: 'm' },
      { type: 'TOOL_CALL_RESULT', toolCallId: 'm', messageId: 't', content: 'sent' },
    ];
    const frames = [
      { type: 'RUN_STARTED', threadId: 'conv-1', runId: 'run-1' },
      ...(ran ? call : []),
      { type: 'RUN_ERROR', message: 'upstream 5xx' },
    ];
    serve(() => Promise.resolve(sseResponse(frames)));
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    sendPrompt('send it');
    const alert = await screen.findByRole('alert');
    if (ran) expect(alert.textContent).toContain('the steps above show what was done');
    expect(/try again/i.test(alert.textContent)).toBe(!ran);
  });

  it('does not give back a message the server had, found after a retry', async () => {
    let posts = 0;
    serve(() => {
      posts += 1;
      return posts === 1
        ? Promise.reject(new TypeError('network changed'))
        : Promise.resolve(new Response('', { status: 422 }));
    });
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    sendPrompt('already there');
    await waitFor(
      () => {
        expect(posts).toBe(2);
      },
      { timeout: 4000 },
    );
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Stop the current response' })).toBeNull();
    });
    expect(readUnsent('conv-1')).toBe('');
  });

  it('gives nothing back when the person stops a run', async () => {
    const runs = (signal: AbortSignal | null | undefined) =>
      new ReadableStream<Uint8Array>({
        start(stream) {
          const started = { type: 'RUN_STARTED', threadId: 'conv-1', runId: 'run-1' };
          stream.enqueue(new TextEncoder().encode(sseBody([started])));
          signal?.addEventListener('abort', () => {
            stream.error(new DOMException('stopped', 'AbortError'));
          });
        },
      });
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) =>
        Promise.resolve(
          url === '/agent/run'
            ? new Response(runs(init?.signal), {
                headers: { 'Content-Type': 'text/event-stream' },
              })
            : messagesSnapshotResponse([]),
        ),
      ),
    );
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    sendPrompt('stop this');
    fireEvent.click(await screen.findByRole('button', { name: 'Stop the current response' }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Stop the current response' })).toBeNull();
    });
    expect(readUnsent('conv-1')).toBe('');
  });

  // CRED-05: a zero-credit identity is refused BEFORE the model is called, and the sentinel
  // cmd/aura/llm_client.go marshals rides the RUN_ERROR message. The slot names the identity and
  // says who to ask — and carries NO figure, because the only numbers available at refusal time
  // are a drifting duplicate of the ledger and the provider's 30-40s-lagged counter (M-07).
  it('renders the zero-credit refusal in the error slot, naming the identity and no amount', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (typeof url === 'string' && url.startsWith('/api/me')) {
          return Promise.resolve(
            jsonResponse({
              identity_id: 'id-alice',
              name: 'alice@example.com',
              capabilities: ['agent.run'],
            }),
          );
        }
        return Promise.resolve(
          isHistoryURL(url)
            ? messagesSnapshotResponse([])
            : sseResponse([
                { type: 'RUN_STARTED', threadId: 'conv-1', runId: 'run-1' },
                {
                  type: 'RUN_ERROR',
                  message:
                    '{"error":"credit_exhausted","hint":"Ask an administrator to add credit under Settings → People"}',
                },
              ]),
        );
      }),
    );
    renderChat(<ExternalStoreChat threadId="conv-1" />);
    sendPrompt('spend');

    const alert = await screen.findByText(/has no remaining credit for this turn/);
    expect(alert.textContent).toBe(
      'alice@example.com has no remaining credit for this turn. Ask an administrator to add credit under Settings → People.',
    );
    expect(alert.getAttribute('role')).toBe('alert');
    expect(alert.className).toContain('text-danger');
    // No balance figure anywhere in the refusal.
    expect(alert.textContent).not.toMatch(/\$|\d/);
  });
});
