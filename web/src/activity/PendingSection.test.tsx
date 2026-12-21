import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, renderHook, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../i18n/i18n';
import type { Approval } from '../approvals/useApprovals';
import { useThreadMessageDrafts, type MessageDraft } from '../approvals/useThreadMessageDrafts';
import { CONVERSATIONS_KEY } from '../conversations/useConversations';
import { serve, snapshot, urlOf } from '../test/activityServer';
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
    const link = await screen.findByRole('link', {
      name: 'Send a message · a dvdmarchetto@gmail.com',
    });
    expect(link).toHaveClass('line-clamp-2');
    expect(link).toHaveAttribute('href', '/c/conv-a');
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
    const link = await screen.findByRole('link', {
      name: `${title} · a anna@example.com, ••••`,
    });
    expect(link).toHaveClass('line-clamp-2');
  });

  it("puts the conversation's title on the row's second line", async () => {
    serve(snapshot(), { approvals: [MAIL] });
    renderSection();
    const link = await screen.findByRole('link', { name: /^Send a message/ });
    const row = link.closest('li');
    expect(row).not.toBeNull();
    const second = within(row as HTMLElement).getByText('Viaggio a Roma');
    expect(second.tagName).toBe('P');
    expect(link.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('shows the conversation titles once the conversations list fills', async () => {
    const fetchMock = serve(snapshot(), { approvals: [MAIL] });
    const { client } = renderSection({ withConversations: false });
    await screen.findByRole('link', { name: /^Send a message/ });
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
    const thread = renderHook(() => useThreadMessageDrafts('conv-b', false, vi.fn()), { wrapper });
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
