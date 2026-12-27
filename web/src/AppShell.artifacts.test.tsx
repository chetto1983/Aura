import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useNavigate } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import './i18n/i18n';
import { AppShell } from './AppShell';
import { useSidePanelSlot, type SidePanelSlot } from './shell/sidePanelContext';
import { htmlVersions } from './test/htmlArtifactVersions';
import { mediaQueryList, switchableMatchMedia } from './test/mediaQuery';
import { DESKTOP_QUERY } from './shell/breakpoints';

// AppShell 37B plan 07 — the Artefatti panel INTEGRATION into the chat shell:
//  - a header doc toggle shows/hides the panel; open/closed state persists (D-03);
//  - at/above `lg` the panel is a third ResizablePanel (id chat-artifacts) whose
//    membership is driven dynamically so the persisted 2-panel layout key is untouched
//    (D-02, RESEARCH Pattern 1 — no CHAT_SHELL_LAYOUT_ID bump);
//  - below `lg` (matchMedia mock) the panel content routes through the shared right
//    Drawer instead of the ResizablePanel (D-04);
//  - onArtifact invalidates ['assets', threadId] and auto-opens the panel exactly once
//    per thread, re-arming on thread change (D-11).
// The heavy shell children are mocked to trivial stubs so the test isolates AppShell's
// own mount/toggle/wiring logic (ArtifactsPanel itself is covered by plan 06).

// Capture the props ExternalStoreChat receives so the onArtifact wiring is observable and can be
// fired directly (as the SSE pump does in production).
// The slot the chat sees is how a chat card opens an artifact in the side panel.
let lastChat: { threadId?: string; onArtifact?: (assetId?: string) => void } = {};
let chatSlot: SidePanelSlot | null = null;
vi.mock('./chat/ExternalStoreChat', () => ({
  ExternalStoreChat: (props: { threadId: string; onArtifact?: (assetId?: string) => void }) => {
    lastChat = props;
    chatSlot = useSidePanelSlot();
    return <div data-testid="chat-lane" data-thread={props.threadId} />;
  },
}));
vi.mock('./chat/attachments/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./chat/attachments/api')>()),
  listThreadAssets: vi.fn(() => Promise.resolve(htmlVersions(2))),
}));
vi.mock('./chat/artifacts/HtmlArtifactViewer', () => import('./test/htmlArtifactViewerStub'));
vi.mock('./chat/artifacts/ArtifactsPanel', () => ({
  ArtifactsPanel: ({ threadId, onClose }: { threadId: string; onClose: () => void }) => (
    <div data-testid="artifacts-panel" data-thread={threadId}>
      <button type="button" onClick={onClose}>
        panel-close
      </button>
    </div>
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
  useCreateConversation: () => ({ mutateAsync: vi.fn(), isPending: false }),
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

const NAV_KEY = 'react-resizable-panels:aura-chat-shell-v3:chat-navigation:chat-workspace';
const ART_KEY =
  'react-resizable-panels:aura-chat-shell-v3:chat-navigation:chat-workspace:chat-artifacts';
const SEED_2PANEL = JSON.stringify({ 'chat-navigation': 220, 'chat-workspace': 800 });
const TOGGLE_LABEL = 'Toggle the artifacts panel';

function setViewport(isDesktop: boolean): void {
  window.matchMedia = (query: string) =>
    mediaQueryList(query, isDesktop && query === DESKTOP_QUERY);
}

// A minimal in-router control so a test can drive a real thread change (routeId → activeThreadId)
// and prove the one-time auto-open re-arms per thread.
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

function renderShell(initial = '/c/conv-1') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const utils = render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[initial]}>
        <NavHelper />
        <Routes>
          <Route path="/c/:id" element={<AppShell />} />
          <Route path="*" element={<AppShell />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { client, ...utils };
}

function expectRequiredTouchTarget(element: HTMLElement): void {
  const classes = element.getAttribute('class') ?? '';
  expect(element.getAttribute('data-required-touch-target')).not.toBeNull();
  expect(classes).toMatch(/(?:^|\s)(?:min-h-\[44px\]|h-\[44px\])(?:\s|$)/);
  expect(classes).toMatch(/(?:^|\s)(?:min-w-\[44px\]|w-\[44px\])(?:\s|$)/);
}

beforeEach(() => {
  localStorage.clear();
  lastChat = {};
});

afterEach(() => {
  localStorage.clear();
});

describe('AppShell — Artefatti panel mount (desktop ResizablePanel / mobile Drawer)', () => {
  it('is closed by default: no artifacts panel, and the persisted 2-panel key is untouched', async () => {
    setViewport(true);
    localStorage.setItem(NAV_KEY, SEED_2PANEL);
    renderShell();
    await screen.findByTestId('chat-lane');

    expect(screen.queryByTestId('artifacts-panel')).toBeNull();
    expectRequiredTouchTarget(screen.getByLabelText(TOGGLE_LABEL));
    // Dynamic panelIds means the 3-panel key is never read/written while closed.
    expect(localStorage.getItem(NAV_KEY)).toBe(SEED_2PANEL);
    expect(localStorage.getItem(ART_KEY)).toBeNull();
  });

  it('desktop toggle mounts the third ResizablePanel (aside) without corrupting the 2-panel key', async () => {
    setViewport(true);
    localStorage.setItem(NAV_KEY, SEED_2PANEL);
    renderShell();
    await screen.findByTestId('chat-lane');

    fireEvent.click(screen.getByLabelText(TOGGLE_LABEL));

    const panel = await screen.findByTestId('artifacts-panel');
    expect(panel.getAttribute('data-thread')).toBe('conv-1');
    // Desktop surface = a ResizablePanel <aside> (complementary), NOT a dialog Drawer.
    expect(screen.getByRole('complementary', { name: 'Artifacts' })).toBeTruthy();
    expect(screen.queryByRole('dialog', { name: 'Artifacts' })).toBeNull();
    // Opening the panel must not overwrite the existing 2-panel layout.
    expect(localStorage.getItem(NAV_KEY)).toBe(SEED_2PANEL);
  });

  it('persists open state across remount (D-03)', async () => {
    setViewport(true);
    const first = renderShell();
    await screen.findByTestId('chat-lane');
    fireEvent.click(screen.getByLabelText(TOGGLE_LABEL));
    await screen.findByTestId('artifacts-panel');
    expect(localStorage.getItem('aura.shell.side-panel')).toBe('{"kind":"list"}');
    first.unmount();

    renderShell();
    // Restored from localStorage: the panel is open again without a click.
    expect(await screen.findByTestId('artifacts-panel')).toBeTruthy();
  });

  it('below lg the toggle routes to the right Drawer, not the ResizablePanel (D-04)', async () => {
    setViewport(false);
    renderShell();
    await screen.findByTestId('chat-lane');

    // Closed: neither surface renders the panel.
    expect(screen.queryByTestId('artifacts-panel')).toBeNull();

    fireEvent.click(screen.getByLabelText(TOGGLE_LABEL));

    const dialog = await screen.findByRole('dialog', { name: 'Artifacts' });
    expect(dialog.querySelector('[data-testid="artifacts-panel"]')).toBeTruthy();
    // Mobile must NOT mount the desktop ResizablePanel aside.
    expect(screen.queryByRole('complementary', { name: 'Artifacts' })).toBeNull();
  });
});

describe('AppShell — what comes back when the side panel closes below lg', () => {
  function swipe(target: Element, fromX: number, toX: number) {
    const at = (clientX: number) => [{ clientX, clientY: 100 }];
    fireEvent.touchStart(target, { touches: at(fromX) });
    fireEvent.touchMove(target, { touches: at((fromX + toX) / 2) });
    fireEvent.touchMove(target, { touches: at(toX) });
    fireEvent.touchEnd(target, { touches: [], changedTouches: at(toX) });
  }

  it.each([
    ['Escape', true],
    ['a swipe', false],
  ])('closed by %s, the navigation it replaced is back: %s', async (how, restored) => {
    setViewport(false);
    const { container } = renderShell();
    await screen.findByTestId('chat-lane');
    const shell = container.querySelector('.aura-shell');
    if (shell === null) throw new Error('no shell');
    swipe(shell, 6, 400);
    expect(screen.getByRole('dialog', { name: 'Aura' })).toBeTruthy();

    act(() => {
      lastChat.onArtifact?.('asset-1');
    });
    const panel = await screen.findByTestId('artifacts-panel');
    expect(screen.queryByRole('dialog', { name: 'Aura' })).toBeNull();

    if (how === 'Escape') fireEvent.keyDown(panel, { key: 'Escape' });
    else swipe(panel, 40, 400);
    expect(screen.queryByTestId('artifacts-panel')).toBeNull();
    expect(screen.queryByRole('dialog', { name: 'Aura' }) !== null).toBe(restored);
  });
});

describe('AppShell — the navigation drawer across the lg breakpoint', () => {
  // CSS hides it from `lg` up, but an open drawer still takes the next Back.
  it('closes when the window widens, and stays closed when it narrows again', async () => {
    const media = switchableMatchMedia(false, DESKTOP_QUERY);
    window.matchMedia = media.matchMedia;
    const { container } = renderShell();
    await screen.findByTestId('chat-lane');
    const shell = container.querySelector('.aura-shell');
    if (shell === null) throw new Error('no shell');
    const at = (clientX: number) => [{ clientX, clientY: 100 }];
    fireEvent.touchStart(shell, { touches: at(6) });
    fireEvent.touchMove(shell, { touches: at(200) });
    fireEvent.touchMove(shell, { touches: at(400) });
    fireEvent.touchEnd(shell, { touches: [], changedTouches: at(400) });
    expect(screen.getByRole('dialog', { name: 'Aura' })).toBeTruthy();

    act(() => {
      media.set(true);
    });
    expect(screen.queryByRole('dialog', { name: 'Aura' })).toBeNull();
    act(() => {
      media.set(false);
    });
    expect(screen.queryByRole('dialog', { name: 'Aura' })).toBeNull();
  });

  it('is not opened by a swipe from `lg` up', async () => {
    setViewport(true);
    const { container } = renderShell();
    await screen.findByTestId('chat-lane');
    const shell = container.querySelector('.aura-shell');
    if (shell === null) throw new Error('no shell');
    const at = (clientX: number) => [{ clientX, clientY: 100 }];
    fireEvent.touchStart(shell, { touches: at(6) });
    fireEvent.touchMove(shell, { touches: at(200) });
    fireEvent.touchMove(shell, { touches: at(400) });
    fireEvent.touchEnd(shell, { touches: [], changedTouches: at(400) });
    expect(screen.queryByRole('dialog', { name: 'Aura' })).toBeNull();
  });
});

describe('AppShell — onArtifact handler (invalidate + one-time auto-open, D-11)', () => {
  it('is wired to ExternalStoreChat and invalidates ["assets", threadId] when fired', async () => {
    setViewport(true);
    const { client } = renderShell();
    await screen.findByTestId('chat-lane');
    expect(typeof lastChat.onArtifact).toBe('function');

    const spy = vi.spyOn(client, 'invalidateQueries');
    act(() => {
      lastChat.onArtifact?.('asset-1');
    });

    expect(spy).toHaveBeenCalledWith({ queryKey: ['assets', 'conv-1'] });
  });

  it('auto-opens once per thread: no reopen after manual close, re-arms on thread change', async () => {
    setViewport(true);
    renderShell();
    await screen.findByTestId('chat-lane');
    expect(screen.queryByTestId('artifacts-panel')).toBeNull();

    // First artifact in conv-1 auto-opens the panel exactly once.
    act(() => {
      lastChat.onArtifact?.();
    });
    expect(await screen.findByTestId('artifacts-panel')).toBeTruthy();

    // The user closes it; a subsequent artifact in the SAME thread must NOT reopen it.
    fireEvent.click(screen.getByText('panel-close'));
    await waitFor(() => {
      expect(screen.queryByTestId('artifacts-panel')).toBeNull();
    });
    act(() => {
      lastChat.onArtifact?.();
    });
    expect(screen.queryByTestId('artifacts-panel')).toBeNull();

    // Switching threads re-arms the guard: conv-2's first artifact auto-opens again.
    fireEvent.click(screen.getByText('go-conv-2'));
    await waitFor(() => {
      expect(lastChat.threadId).toBe('conv-2');
    });
    act(() => {
      lastChat.onArtifact?.();
    });
    expect(await screen.findByTestId('artifacts-panel')).toBeTruthy();
  });
});

describe('AppShell — unsent changes across the lg breakpoint', () => {
  const pick = {
    source: 'aura-annotate',
    type: 'pick',
    kind: 'element',
    selector: '#kpi',
    tag: 'h2',
    text: 'Ordini',
    rect: { x: 0, y: 0, width: 100, height: 20 },
  };
  const post = (data: unknown) => {
    act(() => {
      window.dispatchEvent(
        new MessageEvent('message', {
          data,
          source: screen.getByTitle<HTMLIFrameElement>('artifact frame').contentWindow,
        }),
      );
    });
  };
  // Starts changing if it is off (it ends on the breakpoint swap), then points and writes.
  async function changeFromFrame(n: number, note: string) {
    const change = await screen.findByRole('button', { name: 'Change' });
    if (change.getAttribute('aria-pressed') !== 'true') fireEvent.click(change);
    post(pick);
    post({ source: 'aura-annotate', type: 'at', n, rect: pick.rect });
    fireEvent.change(await screen.findByRole('textbox', { name: 'Change to Title “Ordini”' }), {
      target: { value: note },
    });
  }
  const openArtifact = () => {
    act(() => {
      chatSlot?.openArtifact(
        { assetId: 'html-1', fileName: 'kpi.html', mimeType: 'text/html' },
        'chat',
      );
    });
  };
  const rowsIn = (surface: HTMLElement) =>
    within(surface)
      .getAllByRole('listitem')
      .map((row) => row.textContent);

  it('keeps the changes and their numbers through a flip both ways', async () => {
    const media = switchableMatchMedia(true, DESKTOP_QUERY);
    window.matchMedia = media.matchMedia;
    renderShell();
    await screen.findByTestId('chat-lane');
    openArtifact();
    await changeFromFrame(1, 'più piccolo');
    await changeFromFrame(2, 'in verde');

    act(() => {
      media.set(false);
    });
    // The drawer opens on its own: the changes are not left out of sight.
    const drawer = await screen.findByRole('dialog', { name: 'kpi.html' });
    const rows = ['1Title “Ordini”più piccolo', '2Title “Ordini”in verde'];
    expect(rowsIn(drawer)).toEqual(rows);

    act(() => {
      media.set(true);
    });
    const panel = await screen.findByRole('complementary', { name: 'kpi.html' });
    expect(rowsIn(panel)).toEqual(rows);
    // Numbering goes on where it was.
    await changeFromFrame(3, 'più in alto');
    expect(within(panel).getByRole('button', { name: 'Remove change 3' })).toBeTruthy();
  });

  it('another tenant leaves them with their version', async () => {
    const media = switchableMatchMedia(true, DESKTOP_QUERY);
    window.matchMedia = media.matchMedia;
    renderShell();
    await screen.findByTestId('chat-lane');
    openArtifact();
    await changeFromFrame(1, 'più piccolo');
    act(() => {
      media.set(false);
    });
    await screen.findByRole('dialog', { name: 'kpi.html' });
    act(() => {
      media.set(true);
    });
    fireEvent.click(screen.getByLabelText(TOGGLE_LABEL));
    await screen.findByTestId('artifacts-panel');
    openArtifact();
    await screen.findByTestId('viewer-html-1');
    expect(await screen.findByRole('button', { name: /più piccolo/ })).toBeTruthy();
  });
});
