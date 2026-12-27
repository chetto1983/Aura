import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import type { Approval } from '../../approvals/useApprovals';
import { ExternalStoreChat } from '../ExternalStoreChat';
import type { ThreadOpenAt } from '../ExternalStoreChat_props';
import { approvalsFetch, first, historyResponse, renderChat, row } from './approvalChatHarness';

beforeEach(async () => {
  await i18n.changeLanguage('en');
  vi.stubGlobal('CSS', { escape: (value: string) => value });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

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

async function decline() {
  const button = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Decline' });
  await waitFor(() => {
    expect(button().disabled).toBe(false);
  });
  fireEvent.click(button());
}

// The card the approvals of a turn share, in the thread it belongs to (spec 2026-12-22).
describe('ExternalStoreChat shared approval card', () => {
  // The server's order is arbitrary for calls made together; the history knows Aura's.
  it('lists the approvals in the order of the calls, once the history says it', async () => {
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

  // The history only orders them: without it they still have to be answered.
  it('a history that fails to load still shows the approvals', async () => {
    const answers = approvalsFetch([parked('ga', 'a'), parked('gb', 'b')], []);
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string, init?: RequestInit) =>
        input === '/threads/c-1/messages?from=1'
          ? Promise.resolve(new Response('down', { status: 500 }))
          : (answers as unknown as typeof fetch)(input, init),
      ),
    );
    renderChat(<ExternalStoreChat threadId="c-1" />);
    expect(await screen.findByText('Approve a?')).toBeTruthy();
    expect(screen.getAllByRole('listitem')).toHaveLength(2);
    await decline();
    expect(await screen.findByText('Approve b?')).toBeTruthy();
  });

  // The gate asks for the first request the server lists, here a question above the card.
  it('after a decision the focus goes to the next line, also under a question', async () => {
    const rows = [row('q', 'Which board?'), parked('ga', 'a'), parked('gb', 'b')];
    const answers = approvalsFetch(rows, [], history);
    vi.stubGlobal('fetch', answers);
    const focused: (string | undefined)[] = [];
    renderChat(<ExternalStoreChat threadId="c-1" />);
    const card = await screen.findByRole('form', { name: '2 requests to approve' });
    document.addEventListener('focusin', (event) => {
      const { target } = event;
      if (target instanceof HTMLElement) {
        focused.push(target.closest<HTMLElement>('[data-approval-token]')?.dataset.approvalToken);
      }
    });
    const inCard = within(card);
    await waitFor(() => {
      expect(inCard.getByRole<HTMLButtonElement>('button', { name: 'Decline' }).disabled).toBe(
        false,
      );
    });
    const polls = () => answers.mock.calls.filter(([url]) => url === '/api/approvals').length;
    const before = polls();
    fireEvent.click(inCard.getByRole('button', { name: 'Decline' }));
    await inCard.findByText('Approve b?');
    await waitFor(() => {
      expect(polls()).toBeGreaterThan(before);
    });
    await act(() => new Promise((resolve) => setTimeout(resolve, 100)));
    expect(new Set(focused)).toEqual(new Set(['gb']));
    expect(document.activeElement).toBe(inCard.getByRole('button', { expanded: true }));
  });

  it('another language keeps the cards, and what was typed in one', async () => {
    const { options: _, ...question } = row('q', 'Which board?');
    const answers = approvalsFetch([question], [], history);
    vi.stubGlobal('fetch', answers);
    renderChat(<ExternalStoreChat threadId="c-1" />);
    const field = await screen.findByLabelText<HTMLTextAreaElement>('Your answer');
    fireEvent.change(field, { target: { value: 'The blue one' } });
    await act(() => i18n.changeLanguage('it'));
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
    expect(screen.getByLabelText('La tua risposta')).toBe(field);
    expect(field.value).toBe('The blue one');
    expect(
      answers.mock.calls.filter(([url]) => url === '/threads/c-1/messages?from=1'),
    ).toHaveLength(1);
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

  /** openAt: the first thread was opened from a search hit, which gives it a viewport of its own. */
  function renderThread(openAt?: ThreadOpenAt) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const thread = (id: string) => (
      <QueryClientProvider client={client}>
        <ExternalStoreChat threadId={id} openAt={openAt} />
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
    await decline();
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

  // The answer asks for its own thread's history, which must not land in the one now open.
  it.each([
    ['the list', undefined],
    ['a search hit', { threadId: 'c-1', seq: 1, nonce: 1 }],
  ])(
    'a late reply to one of two, in a thread opened from %s, leaves the next thread alone',
    async (_, openAt) => {
      const says = (id: string, content: string) => ({ id, role: 'assistant', content });
      const base = approvalsFetch(
        [parked('gate', 'a'), parked('gb', 'b')],
        [],
        [says('msg-1', 'From the first'), ...history],
      ) as unknown as typeof fetch;
      const answers = vi.fn((input: string, init?: RequestInit) =>
        input === '/threads/c-2/messages?from=1'
          ? Promise.resolve(
              historyResponse([
                says('msg-1', 'From the second'),
                { id: 'm', role: 'assistant', toolCalls: [call('a')] },
              ]),
            )
          : base(input, init),
      );
      const letGo = heldReplies(answers);
      const { open } = renderThread(openAt);
      await declineOnly(answers);
      open('c-2');
      expect(await screen.findByText('From the second')).toBeTruthy();
      letGo();
      await act(() => new Promise((resolve) => setTimeout(resolve, 50)));
      expect(screen.getByText('From the second')).toBeTruthy();
      expect(screen.queryByText('From the first')).toBeNull();
      expect(screen.queryByText('Refused')).toBeNull();
      expect(
        answers.mock.calls.filter(([url]) => url === '/threads/c-1/messages?from=1'),
      ).toHaveLength(1);
    },
  );

  // Call ids repeat across threads: a late reply must not mark another thread's call.
  it('a reply that comes back after a thread switch marks, says and resumes nothing there', async () => {
    const oneCall = [{ id: 'm', role: 'assistant', toolCalls: [call('a')] }];
    const runRequests: RequestInit[] = [];
    const base = approvalsFetch(
      [{ ...row('gate', 'Approve it?'), kind: 'approval', tool_call_id: 'a' }],
      runRequests,
      oneCall,
    ) as unknown as typeof fetch;
    const answers = vi.fn((input: string, init?: RequestInit) =>
      input === '/threads/c-2/messages?from=1'
        ? Promise.resolve(historyResponse(oneCall))
        : base(input, init),
    );
    const letGo = heldReplies(answers);
    const { open } = renderThread();
    await declineOnly(answers);
    open('c-2');
    expect(screen.queryByText('Approve it?')).toBeNull();
    await waitFor(() => {
      expect(answers).toHaveBeenCalledWith('/threads/c-2/messages?from=1', expect.anything());
    });
    expect(await screen.findByTestId('tool-row')).toBeTruthy();
    const polls = () => answers.mock.calls.filter(([url]) => url === '/api/approvals').length;
    const before = polls();
    letGo();
    // An answer that got through asks for the list again.
    await waitFor(() => {
      expect(polls()).toBeGreaterThan(before);
    });
    // Nothing is said of an answer this thread did not get.
    expect(screen.getByTestId('thread-approvals').textContent).toBe('');
    expect(screen.queryByText('Refused')).toBeNull();
    expect(runRequests).toHaveLength(0);
  });
});
