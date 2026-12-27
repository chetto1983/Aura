import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useLocation, useNavigate } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import './i18n/i18n';
import { AppShell } from './AppShell';
import { IDLE_CHAT_ACTIVITY, usePublishChatActivity } from './chat/presence/chatActivity';
import { serve, snapshot } from './test/activityServer';
import { mediaQueryList } from './test/mediaQuery';
import { DESKTOP_QUERY } from './shell/breakpoints';

// The Activity panel's head shows Aura's presence, so ChatActivityProvider must wrap the panel as
// well as the chat: on the desktop panel and in the drawer below `lg`. The chat stub publishes an
// approval pending in conv-1 only.

vi.mock('./chat/ExternalStoreChat', () => ({
  ExternalStoreChat: ({ threadId }: { threadId: string }) => {
    usePublishChatActivity({
      ...IDLE_CHAT_ACTIVITY,
      threadId,
      runThreadId: threadId,
      approvalPending: threadId === 'conv-1',
    });
    return <div data-testid="chat-lane" />;
  },
}));
vi.mock('./admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: true, isLoading: false }),
}));
vi.mock('./onboarding/onboardingApi', () => ({
  fetchOnboardingStatus: () => Promise.resolve({ required: false }),
}));
vi.mock('./conversations/useConversations', async () => ({
  ...(await import('@/test/mainChat')).mainChatHooks,
  useCreateConversation: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));
vi.mock('./approvals/ThreadApprovalCards', () => ({ ThreadApprovalCards: () => null }));
vi.mock('./conversations/ConversationSidebar', () => ({ ConversationSidebar: () => null }));
vi.mock('./governance/GovernanceWorkspace', () => ({
  default: function Governance() {
    const state = useLocation().state as { page?: string } | null;
    return <div data-testid="governance">{state?.page}</div>;
  },
}));
vi.mock('./chat/RuntimeFooter', () => ({ RuntimeFooter: () => null }));
vi.mock('./shell/BottomDock', () => ({
  BottomDock: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}));
vi.mock('./shell/MobileAppSidebar', () => ({
  MobileAppSidebar: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}));
vi.mock('./shell/ShellHeader', () => ({ ShellHeader: () => <header /> }));

function NavHelper() {
  const navigate = useNavigate();
  return (
    <button
      type="button"
      onClick={() => {
        void navigate('/c/conv-2');
      }}
    >
      go-conv-2
    </button>
  );
}

function renderShell(isDesktop: boolean) {
  window.matchMedia = (query: string) =>
    mediaQueryList(query, isDesktop && query === DESKTOP_QUERY);
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter initialEntries={['/c/conv-1']}>
        <NavHelper />
        <Routes>
          <Route path="/c/:id" element={<AppShell />} />
          <Route path="*" element={<AppShell />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const presences = () => screen.getAllByTestId('agent-presence');

beforeEach(() => {
  localStorage.clear();
  serve(snapshot());
  vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue(undefined);
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => undefined);
});
afterEach(() => {
  localStorage.clear();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('AppShell — Aura at the head of the Activity panel', () => {
  it('shows the disc in the panel at first, in the controls once collapsed, and back', async () => {
    renderShell(true);
    await screen.findByTestId('chat-lane');

    const panel = await screen.findByRole('complementary', { name: 'Activity' });
    await waitFor(() => {
      expect(within(panel).getByTestId('agent-presence')).toHaveAttribute(
        'data-state',
        'awaiting-approval',
      );
    });
    expect(presences()).toHaveLength(1);
    expect(presences()[0]).toHaveAttribute('data-variant', 'panel');

    fireEvent.click(screen.getByRole('button', { name: 'Close the activity panel' }));
    await waitFor(() => {
      expect(presences()[0]).toHaveAttribute('data-variant', 'controls');
    });
    expect(presences()).toHaveLength(1);
    expect(screen.queryByRole('complementary', { name: 'Activity' })).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Activity' }));
    await screen.findByRole('complementary', { name: 'Activity' });
    expect(presences()[0]).toHaveAttribute('data-variant', 'panel');
  });

  it('follows the new thread when the conversation changes with the panel open', async () => {
    renderShell(true);
    await screen.findByTestId('chat-lane');
    await waitFor(() => {
      expect(presences()[0]).toHaveAttribute('data-state', 'awaiting-approval');
    });

    fireEvent.click(screen.getByRole('button', { name: 'go-conv-2' }));

    await waitFor(() => {
      expect(presences()[0]).toHaveAttribute('data-state', 'idle');
    });
    expect(presences()[0]).toHaveAttribute('data-variant', 'panel');
  });

  it('is not stored as collapsed when its link to every task is followed', async () => {
    renderShell(true);
    await screen.findByTestId('chat-lane');

    fireEvent.click(await screen.findByRole('button', { name: 'See all activity' }));
    expect(await screen.findByTestId('governance')).toHaveTextContent('scheduler');
    expect(localStorage.getItem('aura.shell.side-panel')).toBeNull();
  });

  it('closes the drawer below lg when its link to every task is followed', async () => {
    renderShell(false);
    await screen.findByTestId('chat-lane');
    fireEvent.click(await screen.findByRole('button', { name: 'Activity' }));
    const dialog = await screen.findByRole('dialog', { name: 'Activity' });

    fireEvent.click(within(dialog).getByRole('button', { name: 'See all activity' }));

    expect(await screen.findByTestId('governance')).toHaveTextContent('scheduler');
    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: 'Activity' })).toBeNull();
    });
  });

  it('shows it in the drawer below lg too', async () => {
    renderShell(false);
    await screen.findByTestId('chat-lane');

    fireEvent.click(await screen.findByRole('button', { name: 'Activity' }));

    const dialog = await screen.findByRole('dialog', { name: 'Activity' });
    expect(within(dialog).getAllByRole('heading', { name: 'Activity' })).toHaveLength(1);
    expect(within(dialog).getAllByRole('button', { name: /close/i })).toHaveLength(1);
    await waitFor(() => {
      expect(within(dialog).getByTestId('agent-presence')).toHaveAttribute(
        'data-state',
        'awaiting-approval',
      );
    });
  });
});
