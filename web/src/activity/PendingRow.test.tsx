import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../i18n/i18n';
import { gated, mail } from '../approvals/__tests__/approvalCardHarness';
import { ThreadCards } from '../approvals/__tests__/ThreadCards';
import { keepEdits } from '../approvals/messageEdits';
import { useApprovals, type Approval } from '../approvals/useApprovals';
import { CONVERSATIONS_KEY } from '../conversations/useConversations';
import { PendingSection } from './PendingSection';

// An approval of "Da decidere" opened and answered in its row (spec 2026-12-22 "Decide from the
// panel"). The server here lists what still waits, as GET /api/approvals does.

const anna = mail('m-anna', 'Offerta');
const gita = { ...mail('m-gita', 'Gita'), conversation_id: 'conv-b' };
const event = gated('e-1', 'event_id: 1807', {
  title: 'Delete an event',
  recipients: '',
  conversation_id: 'conv-c',
});
const QUESTION: Approval = {
  token: 'q-1',
  conversation_id: 'conv-q',
  kind: 'clarification',
  question: 'Quale città?',
  priority: 0,
};

const server = { waiting: [] as Approval[], status: 200, posts: [] as unknown[] };

function answerFetch(input: string, init?: RequestInit): Promise<Response> {
  const json = (body: unknown, status = 200) =>
    Promise.resolve(new Response(JSON.stringify(body), { status }));
  if (input === '/api/approvals') return json(server.waiting);
  if (input.endsWith('/message')) {
    return json({
      fields: [
        { name: 'subject', value: 'Offerta' },
        { name: 'body', value: 'Ciao,\nsaluti' },
      ],
    });
  }
  const resolve = /\/api\/approvals\/([^/]+)\/resolve$/.exec(input);
  if (resolve !== null) {
    server.posts.push({ token: resolve[1], ...(JSON.parse(init?.body as string) as object) });
    if (server.status !== 200) return json({}, server.status);
    server.waiting = server.waiting.filter((row) => row.token !== resolve[1]);
    return json({ outcome: 'continued', remaining: 0 });
  }
  return json([]);
}

/** The card of the same approvals as the thread draws it. */
function Thread() {
  const rows = useApprovals().data ?? [];
  return (
    <div data-testid="thread">
      <ThreadCards approvals={rows.filter((row) => row.conversation_id === 'conv')} />
    </div>
  );
}

function show(waiting: readonly Approval[], beside?: ReactNode) {
  server.waiting = [...waiting];
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData([CONVERSATIONS_KEY, false], [{ ID: 'conv', Title: 'Preventivi' }]);
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <div role="tabpanel" tabIndex={0} aria-label="Approvazioni" data-testid="panel">
          <PendingSection />
        </div>
        {beside}
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return () => act(() => client.refetchQueries());
}

const panel = () => within(screen.getByTestId('panel'));
const row = (name: RegExp) => panel().findByRole('button', { name });
const button = (name: string) => panel().getByRole<HTMLButtonElement>('button', { name });

async function openRow(name: RegExp) {
  fireEvent.click(await row(name));
  await waitFor(() => {
    expect(button('Non inviare').disabled).toBe(false);
  });
}

beforeEach(async () => {
  await i18n.changeLanguage('it');
  Object.assign(server, { waiting: [], status: 200, posts: [] });
  vi.stubGlobal('fetch', vi.fn(answerFetch));
});
afterEach(() => {
  keepEdits(new Set());
  keepEdits(new Set());
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('PendingRow', () => {
  it('opens in place on its card, one at a time and none by itself', async () => {
    show([anna, gita, event]);
    const first = await row(/^Send a message.*Offerta/);
    const second = await row(/^Send a message.*Gita/);
    for (const toggle of [first, second]) expect(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(panel().queryByTestId('approval-args')).toBeNull();

    fireEvent.click(first);
    expect(first).toHaveAttribute('aria-expanded', 'true');
    expect(document.getElementById(first.getAttribute('aria-controls') ?? '')).toHaveTextContent(
      'Offerta',
    );
    fireEvent.click(second);
    expect(first).toHaveAttribute('aria-expanded', 'false');
    expect(panel().getByTestId('approval-args')).toHaveTextContent('Gita');
    fireEvent.click(second);
    expect(panel().queryByTestId('approval-args')).toBeNull();
    expect(server.posts).toEqual([]);
  });

  it("keeps the conversation's title a link, and a question's row one", async () => {
    show([anna, QUESTION]);
    expect(await panel().findByRole('link', { name: 'Preventivi' })).toHaveAttribute(
      'href',
      '/c/conv',
    );
    expect(panel().getByRole('link', { name: 'Quale città?' })).toHaveAttribute(
      'href',
      '/c/conv-q',
    );
    expect(panel().getAllByRole('button')).toHaveLength(1);
  });

  it('takes no answer for 600 ms after it opens, each time', async () => {
    show([anna, gita]);
    const first = await row(/Offerta/);
    const second = await row(/Gita/);
    vi.useFakeTimers();
    for (const toggle of [first, second, first]) {
      fireEvent.click(toggle);
      act(() => {
        vi.advanceTimersByTime(599);
      });
      expect(button('Invia').disabled).toBe(true);
      expect(button('Non inviare').disabled).toBe(true);
      act(() => {
        vi.advanceTimersByTime(1);
      });
      expect(button('Invia').disabled).toBe(false);
    }
  });

  it('asks the server to go on, leaves the list, and gives the focus to the next row', async () => {
    show([anna, event]);
    await openRow(/Offerta/);
    button('Invia').focus();
    fireEvent.click(button('Invia'));
    fireEvent.click(button('Invia'));
    await waitFor(() => {
      expect(panel().queryByRole('button', { name: /Offerta/ })).toBeNull();
    });
    expect(server.posts).toEqual([
      {
        token: 'm-anna',
        action: 'accept',
        content: 'gateway_scope:once:mail__send_message',
        continue: true,
      },
    ]);
    expect(panel().getByRole('status')).toHaveTextContent('Inviata');
    const next = await row(/^Delete an event/);
    expect(next).toHaveFocus();
    expect(next).toHaveAttribute('aria-expanded', 'false');
  });

  it('gives the focus to the panel after the last one', async () => {
    show([anna]);
    await openRow(/Offerta/);
    button('Non inviare').focus();
    fireEvent.click(button('Non inviare'));
    await waitFor(() => {
      expect(panel().queryByRole('heading', { name: 'Da decidere' })).toBeNull();
    });
    expect(server.posts).toEqual([{ token: 'm-anna', action: 'decline', continue: true }]);
    expect(screen.getByTestId('panel')).toHaveFocus();
    expect(panel().getByRole('status')).toHaveTextContent('Non inviata');
  });

  it('says why an answer was not taken, and can be answered again', async () => {
    server.status = 409;
    show([anna]);
    await openRow(/Offerta/);
    fireEvent.click(button('Invia'));
    const busy = i18n.t('approval.card.busy');
    expect(await panel().findByText(busy)).toBeInTheDocument();
    // Closed, the row still says it.
    fireEvent.click(await row(/^Send a message/));
    expect(panel().getByText(busy)).toBeInTheDocument();
    server.status = 200;
    await openRow(/Offerta/);
    fireEvent.click(button('Invia'));
    await waitFor(() => {
      expect(server.waiting).toEqual([]);
    });
    expect(server.posts).toHaveLength(2);
  });

  it('says so when a text being written goes with its message', async () => {
    const reread = show([anna]);
    await openRow(/Offerta/);
    fireEvent.click(button('Modifica'));
    fireEvent.change(await panel().findByLabelText('subject'), { target: { value: 'Nuova' } });
    server.waiting = [];
    await reread();
    const said = await panel().findByText('Send a message · anna@x.test · Non più in attesa');
    expect(said).not.toHaveClass('sr-only');
    expect(panel().queryByLabelText('subject')).toBeNull();
  });

  it('leaves in silence when it is answered elsewhere and nothing was being written', async () => {
    const reread = show([anna]);
    await openRow(/Offerta/);
    server.waiting = [];
    await reread();
    await waitFor(() => {
      expect(panel().queryByRole('heading')).toBeNull();
    });
    expect(panel().getByRole('status')).toHaveTextContent('');
  });
});

describe('one approval, in the thread and in the panel', () => {
  const thread = () => within(screen.getByTestId('thread'));

  it('shares the correction both ways, and sends it from either', async () => {
    show([anna], <Thread />);
    await openRow(/Offerta/);
    fireEvent.click(thread().getByRole('button', { name: 'Modifica' }));
    fireEvent.change(await thread().findByLabelText('subject'), { target: { value: 'Prima' } });
    expect(panel().getByLabelText('subject')).toHaveValue('Prima');
    expect(button('Invia').disabled).toBe(true);
    fireEvent.click(thread().getByRole('button', { name: 'Salva' }));
    expect(panel().getByTestId('approval-args')).toHaveTextContent('Prima');

    fireEvent.click(button('Modifica'));
    fireEvent.change(panel().getByLabelText('subject'), { target: { value: 'Seconda' } });
    fireEvent.click(button('Salva'));
    expect(thread().getByTestId('approval-args')).toHaveTextContent('Seconda');

    await waitFor(() => {
      expect(button('Invia').disabled).toBe(false);
    });
    fireEvent.click(button('Invia'));
    await waitFor(() => {
      expect(thread().queryByRole('form')).toBeNull();
    });
    expect(server.posts).toMatchObject([{ action: 'accept', edits: { subject: 'Seconda' } }]);
  });

  it('decided in the thread, it closes in the panel', async () => {
    show([anna], <Thread />);
    await openRow(/Offerta/);
    fireEvent.click(thread().getByRole('button', { name: 'Non inviare' }));
    await waitFor(() => {
      expect(panel().queryByRole('button')).toBeNull();
    });
    expect(server.posts).toHaveLength(1);
  });
});
