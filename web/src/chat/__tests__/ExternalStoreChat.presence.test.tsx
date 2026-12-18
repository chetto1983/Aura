import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import type { Approval } from '../../approvals/useApprovals';
import type { MessageDraft } from '../../approvals/useThreadMessageDrafts';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { useChatActivity } from '../presence/chatActivity';
import { ChatActivityProvider } from '../presence/ChatActivityProvider';

// What ExternalStoreChat publishes to the toolbar's presence: a parked approval, and a message
// draft awaiting review, both read as "waiting for your approval".

function json(value: unknown): Response {
  return new Response(JSON.stringify(value), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

const APPROVAL: Approval = {
  token: 'tok-1',
  conversation_id: 'c-1',
  kind: 'approval',
  question: 'Deploy to production?',
  options: ['Yes'],
  priority: 0,
};

const DRAFT: MessageDraft = {
  id: 'draft-1',
  conversation_id: 'c-1',
  channel: 'email',
  status: 'pending',
  arguments: { to: ['alex@example.com'], subject: 'Lunch on Friday?', body: 'Shall we?' },
  expires_at: '2099-01-01T00:00:00Z',
};

function stubFetch(approvals: readonly Approval[], drafts: readonly MessageDraft[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      if (url === '/api/approvals') return Promise.resolve(json(approvals));
      if (url.startsWith('/api/message-drafts?')) return Promise.resolve(json(drafts));
      if (url === '/threads/c-1/messages') {
        return Promise.resolve(json({ type: 'MESSAGES_SNAPSHOT', messages: [] }));
      }
      if (url === '/api/composer/skills') return Promise.resolve(json({ skills: [] }));
      return Promise.resolve(json([]));
    }),
  );
}

function Reader() {
  const activity = useChatActivity();
  return <output data-testid="activity">{JSON.stringify(activity)}</output>;
}

function published(): Record<string, unknown> {
  return JSON.parse(screen.getByTestId('activity').textContent ?? '{}') as Record<string, unknown>;
}

function renderChat() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <ChatActivityProvider>
        <Reader />
        <ExternalStoreChat threadId="c-1" />
      </ChatActivityProvider>
    </QueryClientProvider>,
  );
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  vi.stubGlobal('CSS', { escape: (value: string) => value });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('ExternalStoreChat presence signals', () => {
  it('publishes the thread, idle, with nothing pending', async () => {
    stubFetch([], []);
    renderChat();
    await waitFor(() => {
      expect(published()).toMatchObject({ threadId: 'c-1', running: false });
    });
    expect(published().approvalPending).toBe(false);
  });

  it.each([
    ['a parked approval', [APPROVAL], []],
    ['a message draft awaiting review', [], [DRAFT]],
  ] as const)('publishes an approval pending for %s', async (_, approvals, drafts) => {
    stubFetch(approvals, drafts);
    renderChat();
    await waitFor(() => {
      expect(published().approvalPending).toBe(true);
    });
  });
});
