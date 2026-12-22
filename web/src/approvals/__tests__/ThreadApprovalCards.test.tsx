import { afterEach, describe, expect, it, vi } from 'vitest';
import { useState, type ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import { ThreadApprovalCards } from '../ThreadApprovalCards';
import type { Approval } from '../useApprovals';
import type { ApprovalResolution } from '../useThreadApprovals';
import type { MessageDraft, ThreadMessageDrafts } from '../useThreadMessageDrafts';
import { ThreadScrollContext } from '../../chat/ThreadScrollContext';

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
    <ThreadApprovalCards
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
    <ThreadApprovalCards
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

  describe('bringing a newly mounted card into view', () => {
    // jsdom has no layout: the thread is 100 high and a card sits 300 below its top.
    function inThread(holding: boolean) {
      const viewport = document.createElement('div');
      const rect = vi
        .spyOn(Element.prototype, 'getBoundingClientRect')
        .mockImplementation(function (this: Element) {
          const [top, bottom] = this === viewport ? [0, 100] : [300, 380];
          return { top, bottom, left: 0, right: 0, width: 0, height: bottom - top } as DOMRect;
        });
      const value = { viewportRef: { current: viewport }, ready: !holding };
      const wrap = (ui: ReactNode) => (
        <QueryClientProvider client={client()}>
          <ThreadScrollContext.Provider value={value}>{ui}</ThreadScrollContext.Provider>
        </QueryClientProvider>
      );
      return {
        viewport,
        wrap,
        restore: () => {
          rect.mockRestore();
        },
      };
    }

    const one = approval({ token: 't-1', conversation_id: 'c-1' });
    const two = approval({ token: 't-2', conversation_id: 'c-1', question: 'Second' });

    it('scrolls the thread alone, once per lead card, and not again on a re-render', () => {
      vi.stubGlobal('fetch', stubResolve([]));
      const scrollIntoView = vi.spyOn(Element.prototype, 'scrollIntoView');
      const { viewport, wrap, restore } = inThread(false);
      const wheel = vi.fn();
      viewport.addEventListener('wheel', wheel);
      const { rerender } = render(wrap(<ThreadApprovalCards approvals={[one]} />));
      expect(viewport.scrollTop).toBe(280);
      expect(wheel).toHaveBeenCalledTimes(1);

      viewport.scrollTop = 0;
      rerender(wrap(<ThreadApprovalCards approvals={[one]} isStreaming />));
      expect(viewport.scrollTop).toBe(0);

      // A second card waits below the first: the reader stays at the first.
      rerender(wrap(<ThreadApprovalCards approvals={[one, two]} isStreaming />));
      expect(viewport.scrollTop).toBe(0);

      // The first answered: the next one is the reader's, placed once.
      rerender(wrap(<ThreadApprovalCards approvals={[two]} isStreaming />));
      expect(viewport.scrollTop).toBe(280);
      viewport.scrollTop = 0;
      rerender(wrap(<ThreadApprovalCards approvals={[two]} />));
      expect(viewport.scrollTop).toBe(0);
      expect(scrollIntoView).not.toHaveBeenCalled();
      restore();
      scrollIntoView.mockRestore();
    });

    it('leaves a closed card where it is', () => {
      vi.stubGlobal('fetch', stubResolve([]));
      const { viewport, wrap, restore } = inThread(false);
      render(wrap(<ThreadApprovalCards approvals={[{ ...one, terminal: true }]} />));
      expect(viewport.scrollTop).toBe(0);
      restore();
    });

    it('waits for the thread to settle, then places the card once', () => {
      vi.stubGlobal('fetch', stubResolve([]));
      const { viewport, restore } = inThread(true);
      const cards = <ThreadApprovalCards approvals={[one]} />;
      const at = (ready: boolean) => (
        <QueryClientProvider client={client()}>
          <ThreadScrollContext.Provider value={{ viewportRef: { current: viewport }, ready }}>
            {cards}
          </ThreadScrollContext.Provider>
        </QueryClientProvider>
      );
      const { rerender } = render(at(false));
      expect(viewport.scrollTop).toBe(0);
      rerender(at(true));
      expect(viewport.scrollTop).toBe(280);
      viewport.scrollTop = 0;
      rerender(at(false));
      rerender(at(true));
      expect(viewport.scrollTop).toBe(0);
      restore();
    });

    it('lands a card taller than the thread with its top at the thread top', () => {
      vi.stubGlobal('fetch', stubResolve([]));
      const { viewport, wrap, restore } = inThread(false);
      vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (
        this: Element,
      ) {
        const [top, bottom] = this === viewport ? [0, 100] : [300, 900];
        return { top, bottom } as DOMRect;
      });
      render(wrap(<ThreadApprovalCards approvals={[one]} />));
      expect(viewport.scrollTop).toBe(300);
      restore();
    });

    it('leaves a card already in view where it is', () => {
      vi.stubGlobal('fetch', stubResolve([]));
      const { viewport, wrap, restore } = inThread(false);
      vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(
        () => ({ top: 10, bottom: 60 }) as DOMRect,
      );
      render(wrap(<ThreadApprovalCards approvals={[one]} />));
      expect(viewport.scrollTop).toBe(0);
      restore();
    });

    it('does not move a thread held on a search hit', () => {
      vi.stubGlobal('fetch', stubResolve([]));
      const { viewport, wrap, restore } = inThread(true);
      const { rerender } = render(wrap(<ThreadApprovalCards approvals={[]} />));
      rerender(wrap(<ThreadApprovalCards approvals={[one]} />));
      expect(viewport.scrollTop).toBe(0);
      restore();
    });

    it('does the same for a message draft and an MCP form', () => {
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
      for (const holding of [false, true]) {
        const { viewport, wrap, restore } = inThread(holding);
        const { unmount } = render(
          wrap(<ThreadApprovalCards approvals={[]} messageDrafts={messageDrafts} />),
        );
        expect(viewport.scrollTop, `draft, holding ${String(holding)}`).toBe(holding ? 0 : 280);
        unmount();
        viewport.scrollTop = 0;
        render(wrap(<ThreadApprovalCards approvals={[]} elicitations={[form]} isStreaming />));
        expect(viewport.scrollTop, `form, holding ${String(holding)}`).toBe(holding ? 0 : 280);
        restore();
      }
    });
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
        <ThreadApprovalCards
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
        <ThreadApprovalCards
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
