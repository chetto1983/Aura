import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../i18n/i18n';
import type { Approval } from '../approvals/useApprovals';
import type { MessageDraft } from '../approvals/useThreadMessageDrafts';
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

function renderSection() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData([CONVERSATIONS_KEY, false], [{ ID: 'conv-a', Title: 'Viaggio a Roma' }]);
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <PendingSection />
      </MemoryRouter>
    </QueryClientProvider>,
  );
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
