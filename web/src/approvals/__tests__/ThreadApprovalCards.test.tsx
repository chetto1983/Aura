import { afterEach, describe, expect, it, vi } from 'vitest';
import { useState, type ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import { LEAD_CARD_ATTRIBUTE } from '../../chat/useHeldCard';
import type { Approval } from '../useApprovals';
import type { ApprovalResolution } from '../useThreadApprovals';
import type { MessageDraft, ThreadMessageDrafts } from '../useThreadMessageDrafts';
import { ThreadCards } from './ThreadCards';

function approval(over: Partial<Approval> & Pick<Approval, 'token' | 'conversation_id'>): Approval {
  return { kind: 'clarification', question: 'Pick one', priority: 0, ...over };
}

interface ResolveCall {
  readonly url: string;
  readonly body: unknown;
}

// Resolve answers 200 + the ResolveDirective (Phase A); 'continue' is the in-session verdict
// these thread tests exercise.
function stubResolve(calls: ResolveCall[]) {
  return vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
    calls.push({
      url,
      body: init?.body !== undefined ? JSON.parse(init.body as string) : undefined,
    });
    return Promise.resolve(directiveResponse('continue'));
  });
}

function directiveResponse(outcome: string, remaining = 0): Response {
  return new Response(JSON.stringify({ outcome, remaining }), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

function client() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
}

function first<T>(rows: readonly T[]): T {
  const value = rows[0];
  if (value === undefined) throw new Error('expected at least one row');
  return value;
}

function renderCards(
  approvals: readonly Approval[],
  onResolved?: (resolution: unknown) => void | Promise<void>,
) {
  const qc = client();
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  );
  return render(
    <ThreadCards
      threadId="c-1"
      approvals={approvals}
      {...(onResolved !== undefined ? { onResolved } : {})}
    />,
    { wrapper: Wrapper },
  );
}

function StatefulCards({
  initial,
  onResolved,
}: {
  readonly initial: readonly Approval[];
  readonly onResolved: (resolution: unknown) => void;
}) {
  const [rows, setRows] = useState(initial);
  return (
    <ThreadCards
      threadId="c-1"
      approvals={rows}
      onResolved={(resolution) => {
        const token = (resolution as { approval: Approval }).approval.token;
        setRows((current) => current.filter((row) => row.token !== token));
        onResolved(resolution);
      }}
    />
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('ThreadApprovalCards active-thread presentation', () => {
  it('preserves backend order and exposes focus targets without rendering tokens as text', () => {
    vi.stubGlobal('fetch', stubResolve([]));
    const rows = [
      approval({ token: 't-1', conversation_id: 'c-1', question: 'First' }),
      approval({ token: 't-2', conversation_id: 'c-1', question: 'Second' }),
    ];
    renderCards(rows);

    const cards = screen.getByTestId('thread-approvals');
    expect(cards.textContent?.indexOf('First')).toBeLessThan(
      cards.textContent?.indexOf('Second') ?? 0,
    );
    expect(
      cards.querySelectorAll('[data-approval-token]')[0]?.getAttribute('data-approval-token'),
    ).toBe('t-1');
    expect(screen.queryByText('t-1')).toBeNull();
    expect(screen.queryByText('t-2')).toBeNull();
  });

  it('keeps a keyed one-time announcement alive when the resolved row disappears', async () => {
    const calls: ResolveCall[] = [];
    vi.stubGlobal('fetch', stubResolve(calls));
    const onResolved = vi.fn();
    const qc = client();
    render(
      <QueryClientProvider client={qc}>
        <StatefulCards
          initial={[
            approval({
              token: 't-1',
              conversation_id: 'c-1',
              options: ['Yes'],
            }),
          ]}
          onResolved={onResolved}
        />
      </QueryClientProvider>,
    );

    fireEvent.click(screen.getByRole('option', { name: 'Yes' }));
    fireEvent.click(screen.getByRole('button', { name: 'Answer' }));
    await waitFor(() => {
      expect(onResolved).toHaveBeenCalledTimes(1);
    });
    const resolution = onResolved.mock.calls[0]?.[0] as ApprovalResolution | undefined;
    expect(resolution?.approval.token).toBe('t-1');
    expect(resolution?.action).toBe('accept');
    expect(screen.queryByText('Pick one')).toBeNull();
    const status = screen.getByRole('status');
    expect(status.textContent).toBe('Answered.');
    expect(status.getAttribute('aria-live')).toBe('polite');
    expect(status.getAttribute('aria-atomic')).toBe('true');
    expect(calls[0]?.url).toContain('/api/approvals/t-1/resolve');
  });

  it('does not scroll on its own: the thread scrolls, so a tall card is read at full height', () => {
    vi.stubGlobal('fetch', stubResolve([]));
    renderCards([approval({ token: 't-1', conversation_id: 'c-1' })]);

    const region = screen.getByTestId('thread-approvals');
    expect(region.className).not.toContain('overflow-y-auto');
    expect(region.className).not.toContain('overscroll-contain');
  });

  // The thread finds the card it brings into view by this mark (useHeldCard).
  it('marks the lead card alone, whichever kind it is', () => {
    vi.stubGlobal('fetch', stubResolve([]));
    const draft: MessageDraft = {
      id: 'draft-1',
      conversation_id: 'c-1',
      status: 'pending',
      arguments: { recipient: 'a@b.it', message: 'Hi' },
      expires_at: new Date(Date.now() + 60_000).toISOString(),
    };
    const messageDrafts = {
      drafts: [draft],
      isPending: true,
      isResolving: false,
      error: null,
      resolve: vi.fn(),
    } as unknown as ThreadMessageDrafts;
    const form = {
      question: {
        run_id: 'run-1',
        id: 'form-1',
        server: 'forms',
        message: 'm',
        fields: [],
        deadline: '2026-09-25T10:05:00Z',
      },
    };
    const cards = (leadCard?: string) => (
      <QueryClientProvider client={qc}>
        <ThreadCards
          threadId="c-1"
          approvals={[approval({ token: 't-1', conversation_id: 'c-1' })]}
          messageDrafts={messageDrafts}
          elicitations={[form]}
          leadCard={leadCard}
        />
      </QueryClientProvider>
    );
    const qc = client();
    const { rerender } = render(cards());
    const marks = () =>
      Array.from(screen.getByTestId('thread-approvals').querySelectorAll(':scope > div')).map(
        (card) => card.hasAttribute(LEAD_CARD_ATTRIBUTE),
      );
    expect(marks()).toEqual([false, false, false]);
    for (const [index, id] of ['draft-1', 't-1', 'form-1'].entries()) {
      rerender(cards(id));
      expect(marks(), id).toEqual([0, 1, 2].map((at) => at === index));
    }
  });

  it('keeps the announcement region mounted when the approval list is empty', () => {
    vi.stubGlobal('fetch', stubResolve([]));
    renderCards([]);

    expect(screen.getByRole('status').textContent).toBe('');
  });

  it('forwards resolution-start lifecycle before the successful outcome', async () => {
    vi.stubGlobal('fetch', stubResolve([]));
    const order: string[] = [];
    const qc = client();
    render(
      <QueryClientProvider client={qc}>
        <ThreadCards
          threadId="c-1"
          approvals={[approval({ token: 't-1', conversation_id: 'c-1' })]}
          onResolutionStarted={() => {
            order.push('start');
          }}
          onResolved={() => {
            order.push('resolved');
          }}
        />
      </QueryClientProvider>,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Cancel run' }));

    await waitFor(() => {
      expect(order).toContain('resolved');
    });
    expect(order).toEqual(['start', 'resolved']);
  });

  it('keys repeated local outcomes so each intermediate answer gets a fresh announcement node', async () => {
    vi.stubGlobal('fetch', stubResolve([]));
    const onResolved = vi.fn();
    const qc = client();
    render(
      <QueryClientProvider client={qc}>
        <StatefulCards
          initial={[
            approval({
              token: 't-1',
              conversation_id: 'c-1',
              question: 'First',
              options: ['Yes'],
            }),
            approval({
              token: 't-2',
              conversation_id: 'c-1',
              question: 'Second',
              options: ['Yes'],
            }),
          ]}
          onResolved={onResolved}
        />
      </QueryClientProvider>,
    );

    fireEvent.click(first(screen.getAllByRole('option', { name: 'Yes' })));
    fireEvent.click(first(screen.getAllByRole('button', { name: 'Answer' })));
    await waitFor(() => {
      expect(onResolved).toHaveBeenCalledTimes(1);
    });
    const firstAnnouncement = screen.getByRole('status');
    expect(firstAnnouncement.textContent).toBe('Answered.');

    fireEvent.click(screen.getByRole('option', { name: 'Yes' }));
    fireEvent.click(screen.getByRole('button', { name: 'Answer' }));
    await waitFor(() => {
      expect(onResolved).toHaveBeenCalledTimes(2);
    });
    expect(screen.getByRole('status')).not.toBe(firstAnnouncement);
    expect(screen.getByRole('status').textContent).toBe('Answered.');
  });

  it("draws a mounted server's forms after the approvals, in arrival order", () => {
    const form = (id: string) => ({
      run_id: 'run-1',
      id,
      server: 'forms',
      message: 'm',
      fields: [],
      deadline: '2026-09-25T10:05:00Z',
    });
    render(
      <QueryClientProvider client={client()}>
        <ThreadCards
          threadId="c-1"
          approvals={[approval({ token: 't-1', conversation_id: 'c-1' })]}
          elicitations={[
            { question: form('open') },
            { question: form('done'), outcome: 'declined' },
          ]}
          isStreaming
        />
      </QueryClientProvider>,
    );
    const cards = document.querySelectorAll('[data-approval-token], [data-elicitation-id]');
    const order = Array.from(cards).map(
      (el) => el.getAttribute('data-approval-token') ?? el.getAttribute('data-elicitation-id'),
    );
    expect(order).toEqual(['t-1', 'open', 'done']);
  });
});
