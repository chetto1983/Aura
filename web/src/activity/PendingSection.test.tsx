import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  act,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../i18n/i18n';
import type { Approval } from '../approvals/useApprovals';
import { useThreadMessageDrafts, type MessageDraft } from '../approvals/useThreadMessageDrafts';
import { CONVERSATIONS_KEY } from '../conversations/useConversations';
import { FOLLOW, serve, snapshot, urlOf } from '../test/activityServer';
import type { MailFollow } from './followsApi';
import { PrepareReminderContext } from './prepareReminderContext';
import { PendingSection } from './PendingSection';

const APPROVAL: Approval = {
  token: 't-1',
  conversation_id: 'conv-a',
  kind: 'clarification',
  question: 'Quale città?',
  priority: 0,
};

const DRAFT: MessageDraft = {
  id: 'd-1',
  conversation_id: 'conv-b',
  status: 'pending',
  arguments: { recipient: 'marco@rossi.example', message: 'Ciao' },
  expires_at: '2099-01-01T00:00:00Z',
};

const MAIL: Approval = {
  token: 't-mail',
  conversation_id: 'conv-a',
  kind: 'approval',
  question:
    'Approve mail__send_message (risk=destructive)?\nThis mutating action is WITHHELD until you accept.\nargs: to: dvdmarchetto@gmail.com',
  priority: 0,
  tool_call_id: 'call-mail',
  title: 'Send a message',
  recipients: 'dvdmarchetto@gmail.com',
};

const CONVERSATIONS = [{ ID: 'conv-a', Title: 'Viaggio a Roma' }];

function renderSection({ withConversations = true } = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  if (withConversations) client.setQueryData([CONVERSATIONS_KEY, false], CONVERSATIONS);
  const wrapper = ({ children }: { readonly children: ReactNode }) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>{children}</MemoryRouter>
    </QueryClientProvider>
  );
  render(<PendingSection />, { wrapper });
  return { client, wrapper };
}

describe('PendingSection — the main chat', () => {
  it('is named as the list names it', async () => {
    serve(snapshot(), { approvals: [APPROVAL] });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(
      [CONVERSATIONS_KEY, false],
      [{ ID: 'conv-a', Title: 'Aura', Kind: 'main' }],
    );
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PendingSection />
        </MemoryRouter>
      </QueryClientProvider>,
    );
    expect(await screen.findByText('Chat principale')).toBeInTheDocument();
  });
});

/** Lets both reads answer, so a section that stays absent is absent for good. */
async function settle(fetchMock: ReturnType<typeof serve>) {
  await waitFor(() => {
    const urls = fetchMock.mock.calls.map(([input]) => urlOf(input));
    expect(urls).toEqual(expect.arrayContaining(['/api/approvals', '/api/message-drafts/pending']));
  });
  await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
}

beforeEach(async () => {
  await i18n.changeLanguage('it');
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('PendingSection', () => {
  it('lists the approvals, then the drafts, each linked to its conversation', async () => {
    serve(snapshot(), { approvals: [APPROVAL], drafts: [DRAFT] });
    renderSection();
    expect(await screen.findByRole('heading', { name: 'Da decidere' })).toBeInTheDocument();
    await screen.findByRole('link', { name: 'Messaggio a marco@rossi.example' });
    const links = screen.getAllByRole('link');
    expect(links.map((link) => link.textContent)).toEqual([
      'Quale città?',
      'Messaggio a marco@rossi.example',
    ]);
    expect(links.map((link) => link.getAttribute('href'))).toEqual(['/c/conv-a', '/c/conv-b']);
    expect(screen.getByText('Viaggio a Roma')).toBeInTheDocument();
    expect(screen.getByText('Senza titolo')).toBeInTheDocument();
  });

  it('names a draft without a recipient as a message to send', async () => {
    serve(snapshot(), { drafts: [{ ...DRAFT, arguments: { message: 'Ciao' } }] });
    renderSection();
    expect(await screen.findByRole('link', { name: 'Messaggio da inviare' })).toHaveAttribute(
      'href',
      '/c/conv-b',
    );
  });

  it('leaves out a draft that expired since the server read it', async () => {
    const fetchMock = serve(snapshot(), {
      approvals: [APPROVAL],
      drafts: [{ ...DRAFT, status: 'expired' }],
    });
    renderSection();
    await screen.findByRole('link', { name: 'Quale città?' });
    await settle(fetchMock);
    expect(screen.getAllByRole('link')).toHaveLength(1);
  });

  it('is absent when nothing waits', async () => {
    const fetchMock = serve(snapshot());
    renderSection();
    await settle(fetchMock);
    expect(screen.queryByRole('heading', { name: 'Da decidere' })).toBeNull();
  });

  it("names a tool approval in its tool's own words, as its history row will", async () => {
    serve(snapshot(), { approvals: [MAIL] });
    renderSection();
    await screen.findByRole('button', { name: 'Send a message · a dvdmarchetto@gmail.com' });
    expect(screen.getByText('Send a message · a dvdmarchetto@gmail.com')).toHaveClass(
      'line-clamp-2',
    );
    expect(screen.getByRole('link')).toHaveAttribute('href', '/c/conv-a');
  });

  it('keeps the question of an approval with no title, clamped to two lines', async () => {
    serve(snapshot(), { approvals: [APPROVAL] });
    renderSection();
    expect(await screen.findByRole('link', { name: 'Quale città?' })).toHaveClass('line-clamp-2');
  });

  it('clamps a long title with masked recipients to two lines', async () => {
    const title = 'Invia il resoconto settimanale '.repeat(4).slice(0, 120);
    serve(snapshot(), { approvals: [{ ...MAIL, title, recipients: 'anna@example.com, ••••' }] });
    renderSection();
    expect(await screen.findByText(`${title} · a anna@example.com, ••••`)).toHaveClass(
      'line-clamp-2',
    );
  });

  it("puts the conversation's title on the row's second line", async () => {
    serve(snapshot(), { approvals: [MAIL] });
    renderSection();
    const toggle = await screen.findByRole('button', { name: /^Send a message/ });
    const row = toggle.closest('li');
    expect(row).not.toBeNull();
    const second = within(row as HTMLElement).getByRole('link', { name: 'Viaggio a Roma' });
    expect(toggle.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('shows the conversation titles once the conversations list fills', async () => {
    const fetchMock = serve(snapshot(), { approvals: [MAIL] });
    const { client } = renderSection({ withConversations: false });
    await screen.findByRole('button', { name: /^Send a message/ });
    await settle(fetchMock);
    expect(screen.getByText('Senza titolo')).toBeInTheDocument();
    act(() => {
      client.setQueryData([CONVERSATIONS_KEY, false], CONVERSATIONS);
    });
    expect(await screen.findByText('Viaggio a Roma')).toBeInTheDocument();
  });

  it('drops a draft the moment it is resolved in its conversation', async () => {
    serve(snapshot(), { drafts: [DRAFT] });
    const { wrapper } = renderSection();
    await screen.findByRole('link', { name: 'Messaggio a marco@rossi.example' });
    serve(snapshot());
    const thread = renderHook(
      () => useThreadMessageDrafts('conv-b', false, vi.fn(), (_, follow) => follow()),
      {
        wrapper,
      },
    );
    await act(() => thread.result.current.resolve({ id: DRAFT.id, action: 'decline' }));
    await waitFor(() => {
      expect(screen.queryByRole('link', { name: 'Messaggio a marco@rossi.example' })).toBeNull();
    });
  });

  it('says a read failed and still shows what the other read found', async () => {
    serve(snapshot(), { approvalsStatus: 502, drafts: [DRAFT] });
    renderSection();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Impossibile caricare le decisioni in attesa.',
    );
    expect(
      await screen.findByRole('link', { name: 'Messaggio a marco@rossi.example' }),
    ).toBeInTheDocument();
  });
});

const EXPIRED: MailFollow = { ...FOLLOW, state: 'expired' };

function posts(fetchMock: ReturnType<typeof serve>) {
  return fetchMock.mock.calls
    .filter(([, init]) => init?.method === 'POST')
    .map(([input, init]) => [urlOf(input), init?.body]);
}

const press = (name: RegExp) => {
  fireEvent.click(screen.getByRole('button', { name }));
};

describe('PendingSection, the expired follow-ups', () => {
  it('asks about one with the three choices, linked to where it was asked', async () => {
    serve(snapshot(), { follows: [EXPIRED, { ...FOLLOW, id: 43, subject: 'Ancora aperta' }] });
    renderSection();
    const link = await screen.findByRole('link', {
      name: '«Offerta»: nessuna risposta da Marco Rossi',
    });
    expect(link).toHaveAttribute('href', '/c/conv-a');
    expect(link).toHaveClass('line-clamp-2');
    expect(screen.getByText('Viaggio a Roma')).toBeInTheDocument();
    expect(screen.getAllByRole('button').map((button) => button.textContent)).toEqual([
      'Prepara il sollecito',
      'Ricordamelo tra 3 giorni',
      'Non serve più',
    ]);
    expect(
      screen.getByRole('button', { name: 'Non serve più: Offerta, Marco Rossi' }),
    ).toBeInTheDocument();
    expect(screen.queryByText(/Ancora aperta/)).toBeNull();
  });

  it.each([
    [/^Non serve più/, 'drop'],
    [/^Ricordamelo tra 3 giorni/, 'later'],
  ])('posts %s as %s, and the row leaves', async (name, action) => {
    const fetchMock = serve(snapshot(), { follows: [EXPIRED] });
    renderSection();
    await screen.findByRole('link', { name: /Offerta/ });
    press(name);
    await waitFor(() => {
      expect(screen.queryByRole('link', { name: /Offerta/ })).toBeNull();
    });
    expect(posts(fetchMock)).toEqual([['/api/mail-follows/42/answer', JSON.stringify({ action })]]);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.queryByRole('heading', { name: 'Da decidere' })).toBeNull();
  });

  it('locks the row while its answer runs, so a second press posts nothing', async () => {
    let release: (() => void) | undefined;
    const answered = new Promise<void>((resolve) => {
      release = resolve;
    });
    const fetchMock = serve(snapshot(), { follows: [EXPIRED], answered });
    renderSection();
    await screen.findByRole('link', { name: /Offerta/ });
    press(/^Non serve più/);
    press(/^Non serve più/);
    await waitFor(() => {
      expect(screen.getAllByRole('button').every((button) => button.matches(':disabled'))).toBe(
        true,
      );
    });
    expect(posts(fetchMock)).toHaveLength(1);
    release?.();
  });

  it('says the row is gone when another surface moved it first', async () => {
    serve(snapshot(), { follows: [EXPIRED], answerStatus: 409 });
    renderSection();
    await screen.findByRole('link', { name: /Offerta/ });
    press(/^Non serve più/);
    await waitFor(() => {
      expect(screen.queryByRole('link', { name: /Offerta/ })).toBeNull();
    });
    expect(screen.getByRole('alert')).toHaveTextContent('Nel frattempo è cambiato qualcosa');
  });

  it('says a choice it could not save, and keeps the row', async () => {
    serve(snapshot(), { follows: [EXPIRED], answerStatus: 500 });
    renderSection();
    await screen.findByRole('link', { name: /Offerta/ });
    press(/^Non serve più/);
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'La scelta non è stata salvata. Riprova.',
    );
    expect(screen.getByRole('link', { name: /Offerta/ })).toBeInTheDocument();
  });

  it('keeps the approvals when the follow-ups cannot be read', async () => {
    serve(snapshot(), { approvals: [APPROVAL], followsStatus: 500 });
    renderSection();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Impossibile caricare le decisioni in attesa.',
    );
    expect(screen.getByRole('link', { name: 'Quale città?' })).toBeInTheDocument();
  });

  it('says nothing when the follow-ups are off', async () => {
    const fetchMock = serve(snapshot(), { followsStatus: 503 });
    renderSection();
    await settle(fetchMock);
    expect(screen.queryByRole('heading', { name: 'Da decidere' })).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('shows the mail as plain text, and words a mail without sender or subject', async () => {
    const subject = '<b>Ciao</b> {{counterpart}} $t(activity.title) ' + 'x'.repeat(200);
    serve(snapshot(), {
      follows: [
        { ...EXPIRED, subject },
        { ...EXPIRED, id: 43, subject: '', counterpart: '', conversation_id: null },
      ],
    });
    renderSection();
    expect(
      await screen.findByRole('link', { name: `«${subject}»: nessuna risposta da Marco Rossi` }),
    ).toHaveClass('line-clamp-2');
    const bare = screen.getByText('«(senza oggetto)»: nessuna risposta');
    expect(bare.tagName).toBe('SPAN');
    expect(document.querySelector('b')).toBeNull();
  });

  it('tells two identical rows apart by their number', async () => {
    serve(snapshot(), { follows: [EXPIRED, { ...EXPIRED, id: 43 }] });
    renderSection();
    expect(
      await screen.findByRole('button', { name: 'Non serve più: Offerta, Marco Rossi (n. 42)' }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Non serve più: Offerta, Marco Rossi (n. 43)' }),
    ).toBeInTheDocument();
  });

  it.each([
    ['the conversation it was asked in', 'conv-a'],
    ['a new one when it has none left', null],
  ])('prepares the reminder in %s', async (_where, conversationId) => {
    serve(snapshot(), { follows: [{ ...EXPIRED, conversation_id: conversationId }] });
    const prepare = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PrepareReminderContext.Provider value={prepare}>
            <PendingSection />
          </PrepareReminderContext.Provider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    await screen.findByText(/Offerta/);
    press(/^Prepara il sollecito/);
    await waitFor(() => {
      expect(prepare).toHaveBeenCalledWith(
        conversationId,
        'Prepara il sollecito per la mail «Offerta».',
      );
    });
    expect(prepare).toHaveBeenCalledTimes(1);
  });

  it('asks the server again before preparing: a conversation deleted since gets a new one', async () => {
    serve(snapshot(), { follows: [EXPIRED] });
    const prepare = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PrepareReminderContext.Provider value={prepare}>
            <PendingSection />
          </PrepareReminderContext.Provider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    await screen.findByText(/Offerta/);
    serve(snapshot(), { follows: [{ ...EXPIRED, conversation_id: null }] });
    press(/^Prepara il sollecito/);
    await waitFor(() => {
      expect(prepare).toHaveBeenCalledWith(null, expect.any(String));
    });
  });
});

describe('PendingSection, a follow-up that moved on', () => {
  const listKey = { queryKey: ['mail-follows'] };

  it.each([
    ['is gone', []],
    ['is open again', [{ ...EXPIRED, state: 'open' as const }]],
  ])('prepares nothing for one that %s since the last read', async (_how, follows) => {
    serve(snapshot(), { approvals: [APPROVAL], follows: [EXPIRED] });
    const prepare = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PrepareReminderContext.Provider value={prepare}>
            <PendingSection />
          </PrepareReminderContext.Provider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    await screen.findByRole('link', { name: /Offerta/ });
    serve(snapshot(), { approvals: [APPROVAL], follows });
    press(/^Prepara il sollecito/);
    expect(await screen.findByRole('alert')).toHaveTextContent('Nel frattempo è cambiato qualcosa');
    expect(screen.queryByRole('link', { name: /Offerta/ })).toBeNull();
    expect(prepare).not.toHaveBeenCalled();
  });

  it('prepares nothing when the row cannot be read again', async () => {
    serve(snapshot(), { follows: [EXPIRED] });
    const prepare = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PrepareReminderContext.Provider value={prepare}>
            <PendingSection />
          </PrepareReminderContext.Provider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    await screen.findByRole('link', { name: /Offerta/ });
    serve(snapshot(), { followsStatus: 500 });
    press(/^Prepara il sollecito/);
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Impossibile caricare le decisioni in attesa.',
    );
    expect(prepare).not.toHaveBeenCalled();
  });

  it('watches the list once, however many rows it holds', async () => {
    serve(snapshot(), { follows: [EXPIRED, { ...EXPIRED, id: 43, subject: 'Altra' }] });
    const { client } = renderSection();
    await screen.findByRole('link', { name: /Altra/ });
    expect(client.getQueryCache().find(listKey)?.getObserversCount()).toBe(1);
  });

  it('takes its notice away at the refresh after the one that removed the last row', async () => {
    serve(snapshot(), { follows: [EXPIRED], answerStatus: 409 });
    const { client } = renderSection();
    await screen.findByRole('link', { name: /Offerta/ });
    press(/^Non serve più/);
    await waitFor(() => {
      expect(screen.queryByRole('link', { name: /Offerta/ })).toBeNull();
    });
    expect(screen.getByRole('alert')).toHaveTextContent('Nel frattempo è cambiato qualcosa');
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
    await act(() => client.invalidateQueries(listKey));
    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: 'Da decidere' })).toBeNull();
    });
  });
});
