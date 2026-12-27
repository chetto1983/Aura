import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from './i18n/i18n';
import { AppShell } from './AppShell';
import type { ComposerDraftPrompt } from './chat/Composer';
import { FOLLOW, serve, snapshot, urlOf } from './test/activityServer';
import { mediaQueryList } from './test/mediaQuery';
import { DESKTOP_QUERY } from './shell/breakpoints';

// "Prepara il sollecito" in the Activity panel reaches the composer of the right conversation and
// sends nothing. The chat stub shows what the composer was handed; the composer's own handling of a
// draft is Composer's.

const { createConversation } = vi.hoisted(() => ({
  createConversation: vi.fn(() => Promise.resolve({ ID: 'conv-new' })),
}));

vi.mock('./chat/ExternalStoreChat', () => ({
  ExternalStoreChat: ({
    threadId,
    draftPrompt,
  }: {
    readonly threadId: string;
    readonly draftPrompt?: ComposerDraftPrompt;
  }) => (
    <output data-testid="chat">
      {JSON.stringify([threadId, draftPrompt?.text, draftPrompt?.keepTyped])}
    </output>
  ),
}));
vi.mock('./admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: true, isLoading: false }),
}));
vi.mock('./onboarding/onboardingApi', () => ({
  fetchOnboardingStatus: () => Promise.resolve({ required: false }),
}));
vi.mock('./conversations/useConversations', async () => ({
  ...(await import('@/test/mainChat')).mainChatHooks,
  CONVERSATIONS_KEY: 'conversations',
  useCreateConversation: () => ({ mutateAsync: createConversation, isPending: false }),
}));
vi.mock('./approvals/ThreadApprovalCards', () => ({ ThreadApprovalCards: () => null }));
vi.mock('./conversations/ConversationSidebar', () => ({ ConversationSidebar: () => null }));
vi.mock('./chat/RuntimeFooter', () => ({ RuntimeFooter: () => null }));
vi.mock('./shell/BottomDock', () => ({
  BottomDock: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}));
vi.mock('./shell/MobileAppSidebar', () => ({
  MobileAppSidebar: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}));
vi.mock('./shell/ShellHeader', () => ({ ShellHeader: () => <header /> }));

function renderShell(isDesktop: boolean) {
  window.matchMedia = (query: string) =>
    mediaQueryList(query, isDesktop && query === DESKTOP_QUERY);
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter initialEntries={['/c/conv-1']}>
        <Routes>
          <Route path="*" element={<AppShell />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const SENTENCE = 'Prepara il sollecito per la conversazione seguita n. 42.';

async function pressPrepare(panel: HTMLElement) {
  fireEvent.mouseDown(within(panel).getByRole('tab', { name: /Approvazioni/ }));
  fireEvent.click(await within(panel).findByRole('button', { name: /^Prepara il sollecito/ }));
}

let fetchMock: ReturnType<typeof serve>;

function follow(conversationId: string | null) {
  fetchMock = serve(snapshot(), {
    follows: [{ ...FOLLOW, state: 'expired', conversation_id: conversationId }],
  });
}

beforeEach(async () => {
  localStorage.clear();
  createConversation.mockClear();
  await i18n.changeLanguage('it');
  vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue(undefined);
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => undefined);
});
afterEach(async () => {
  cleanup();
  localStorage.clear();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  await i18n.changeLanguage('en');
});

describe('AppShell — preparing a reminder from the Activity panel', () => {
  it('opens where the follow-up was asked, with the sentence ahead of what is typed', async () => {
    follow('conv-a');
    renderShell(true);
    await screen.findByTestId('chat');
    await pressPrepare(await screen.findByRole('complementary', { name: 'Attività' }));
    await waitFor(() => {
      expect(screen.getByTestId('chat')).toHaveTextContent(
        JSON.stringify(['conv-a', SENTENCE, true]),
      );
    });
    expect(createConversation).not.toHaveBeenCalled();
    expect(fetchMock.mock.calls.map(([input]) => urlOf(input))).not.toContain('/agent/run');
  });

  it('opens the empty page, and makes no chat, when the follow-up has none', async () => {
    follow(null);
    renderShell(true);
    await screen.findByTestId('chat');
    await pressPrepare(await screen.findByRole('complementary', { name: 'Attività' }));
    await waitFor(() => {
      expect(screen.getByTestId('chat')).toHaveTextContent(JSON.stringify(['', SENTENCE, true]));
    });
    expect(createConversation).not.toHaveBeenCalled();
  });

  it('closes the drawer below lg', async () => {
    follow('conv-a');
    renderShell(false);
    await screen.findByTestId('chat');
    fireEvent.click(await screen.findByRole('button', { name: 'Attività' }));
    await pressPrepare(await screen.findByRole('dialog', { name: 'Attività' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: 'Attività' })).toBeNull();
    });
    expect(screen.getByTestId('chat')).toHaveTextContent(
      JSON.stringify(['conv-a', SENTENCE, true]),
    );
  });
});
