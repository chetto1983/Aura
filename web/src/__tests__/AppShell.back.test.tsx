import { StrictMode, useContext, type ReactNode } from 'react';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n/i18n';
import { AppShell } from '../AppShell';
import { PrepareReminderContext } from '../activity/prepareReminderContext';
import type { ComposerDraftPrompt } from '../chat/Composer';
import type { SurfaceIntent } from '../shell/modes';
import { serve, snapshot } from '../test/activityServer';
import { mediaQueryList } from '../test/mediaQuery';

// Back moves between the cockpit's pages: each thing a person does to change page adds one history
// entry, whichever control they used.

const me = vi.hoisted(() => ({
  isAdmin: true,
  loading: false,
  answered: new Set<() => void>(),
  governance: vi.fn(),
  chat: vi.fn(),
  create: () => Promise.resolve({ ID: 'conv-new' }),
  packPins: undefined as ((text: string) => void) | undefined,
  confirmDelete: undefined as (() => void) | undefined,
}));

vi.mock('../admin/useAdmin', async () => {
  const { useSyncExternalStore } = await import('react');
  const subscribe = (answer: () => void) => {
    me.answered.add(answer);
    return () => me.answered.delete(answer);
  };
  return {
    useCapabilities: () => {
      const isLoading = useSyncExternalStore(subscribe, () => me.loading);
      return { isAdmin: me.isAdmin && !isLoading, isLoading };
    },
  };
});
vi.mock('../onboarding/onboardingApi', () => ({
  fetchOnboardingStatus: () => Promise.resolve({ required: false }),
}));
vi.mock('../conversations/useConversations', () => ({
  CONVERSATIONS_KEY: 'conversations',
  useCreateConversation: () => ({
    mutateAsync: () => me.create(),
    isPending: false,
  }),
}));
vi.mock('../approvals/ThreadApprovalCards', () => ({ ThreadApprovalCards: () => null }));
vi.mock('../chat/RuntimeFooter', () => ({ RuntimeFooter: () => null }));
// The real panel; the test only keeps hold of what its pins are packed through.
vi.mock('../shell/useSidePanel', async (importActual) => {
  const actual = await importActual<typeof import('../shell/useSidePanel')>();
  return {
    useSidePanel: (...args: Parameters<typeof actual.useSidePanel>) => {
      me.packPins = args[3];
      return actual.useSidePanel(...args);
    },
  };
});
vi.mock('../shell/BottomDock', () => ({ BottomDock: () => null }));
vi.mock('../mail/PostaWorkspace', () => ({ PostaWorkspace: () => null }));
vi.mock('../documents/DocumentsSurface', () => ({ default: () => null }));
vi.mock('../governance/GovernanceWorkspace', () => ({
  default: () => {
    me.governance();
    return null;
  },
}));
vi.mock('../board/BoardWorkspace', () => ({
  default: ({ onDiscuss }: { onDiscuss: (conversationId: string, draft: string) => void }) => (
    <>
      <button
        onClick={() => {
          onDiscuss('conv-card', '');
        }}
      >
        discuss its conversation
      </button>
      <button
        onClick={() => {
          onDiscuss('', 'about this card');
        }}
      >
        discuss anew
      </button>
    </>
  ),
}));
vi.mock('../shell/ShellHeader', () => ({
  ShellHeader: ({ onModeSelect }: { onModeSelect: (mode: SurfaceIntent) => void }) => (
    <header>
      {(['chat', 'posta', 'board', 'documents'] as const).map((mode) => (
        <button
          key={mode}
          onClick={() => {
            onModeSelect(mode);
          }}
        >
          go {mode}
        </button>
      ))}
    </header>
  ),
}));
vi.mock('../shell/DesktopChatLayout', () => ({
  DesktopChatLayout: ({ workspace }: { workspace: ReactNode }) => workspace,
}));
// The conversation list, out of its drawer so a test reaches it from any page.
vi.mock('../shell/Drawer', () => ({
  Drawer: ({ title, children }: { title: string; children: ReactNode }) =>
    title === 'Aura' ? <nav>{children}</nav> : null,
}));
vi.mock('../shell/MobileAppSidebar', () => ({
  MobileAppSidebar: ({ children }: { children: ReactNode }) => children,
}));
vi.mock('../conversations/ConversationSidebar', () => ({
  ConversationSidebar: ({
    activeId,
    onSelect,
    onOpenHit,
    onDeleted,
  }: {
    readonly activeId: string;
    readonly onSelect: (id: string) => void;
    readonly onOpenHit: (id: string, seq: number) => void;
    readonly onDeleted: (id: string) => void;
  }) => (
    <>
      <button
        onClick={() => {
          onSelect('conv-a');
        }}
      >
        select conversation
      </button>
      <button
        onClick={() => {
          onOpenHit('conv-hit', 3);
        }}
      >
        open hit
      </button>
      <button
        onClick={() => {
          onDeleted(activeId);
        }}
      >
        delete open conversation
      </button>
      <button
        onClick={() => {
          // The callback of the click, as the list's mutation holds it until the server answers.
          me.confirmDelete = () => {
            onDeleted(activeId);
          };
        }}
      >
        confirm the deletion
      </button>
    </>
  ),
}));
vi.mock('../chat/ExternalStoreChat', () => ({
  ExternalStoreChat: function Chat({
    threadId,
    draftPrompt,
    onEnsureThread,
  }: {
    readonly threadId: string;
    readonly draftPrompt?: ComposerDraftPrompt;
    readonly onEnsureThread: () => Promise<string>;
  }) {
    const prepare = useContext(PrepareReminderContext);
    me.chat();
    return (
      <>
        <output data-testid="chat">{JSON.stringify([threadId, draftPrompt?.text])}</output>
        <button onClick={() => void onEnsureThread()}>send first message</button>
        <button
          onClick={() => {
            prepare?.('conv-follow', 'remind them');
          }}
        >
          remind there
        </button>
        <button
          onClick={() => {
            prepare?.(null, 'remind them');
          }}
        >
          remind anew
        </button>
      </>
    );
  },
}));

function cockpit(entry: string | { pathname: string; state: unknown } = '/', strict = false) {
  const router = createMemoryRouter(
    ['/', '/c/:id', '/documents/*'].map((path) => ({ path, element: <AppShell /> })),
    { initialEntries: [entry] },
  );
  const moves: string[] = [];
  let seen = router.state.location.key;
  router.subscribe(({ location, historyAction, navigation }) => {
    if (navigation.state !== 'idle' || location.key === seen) return;
    seen = location.key;
    moves.push(`${historyAction} ${location.pathname}${location.search}`);
  });
  const app = (
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <RouterProvider router={router} />
    </QueryClientProvider>
  );
  render(strict ? <StrictMode>{app}</StrictMode> : app);
  const pushes = () => moves.filter((move) => move.startsWith('PUSH'));
  return { router, moves, pushes };
}

const page = () => document.querySelector('.aura-shell')?.getAttribute('data-surface');

async function tap(name: string) {
  const button = await screen.findByRole('button', { name });
  await act(async () => {
    fireEvent.click(button);
    await Promise.resolve();
  });
}

async function back(router: ReturnType<typeof cockpit>['router']) {
  await act(() => router.navigate(-1));
}

let worker: EventTarget;

beforeEach(() => {
  localStorage.clear();
  me.isAdmin = true;
  me.governance.mockClear();
  me.chat.mockClear();
  me.loading = false;
  me.create = () => Promise.resolve({ ID: 'conv-new' });
  window.matchMedia = (query: string) => mediaQueryList(query, false);
  worker = new EventTarget();
  Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: worker });
  serve(snapshot());
});

afterEach(() => {
  cleanup();
  Reflect.deleteProperty(navigator, 'serviceWorker');
  localStorage.clear();
  vi.unstubAllGlobals();
});

describe('AppShell — Back returns to the page before', () => {
  it.each(['posta', 'documents'])('opens a conversation from %s in one entry', async (from) => {
    for (const [control, path] of [
      ['select conversation', '/c/conv-a'],
      ['New chat', '/c/conv-new'],
      ['open hit', '/c/conv-hit'],
    ] as const) {
      const { router, pushes } = cockpit('/c/before');
      await tap(`go ${from}`);
      const earlier = pushes().length;
      await tap(control);
      expect(pushes().slice(earlier)).toEqual([`PUSH ${path}`]);
      expect(page()).toBe('chat');
      await back(router);
      expect(page()).toBe(from);
      cleanup();
    }
  });

  it('adds one entry for the open conversation from another page, none from the chat', async () => {
    const { pushes } = cockpit('/c/conv-a');
    await tap('select conversation');
    expect(pushes()).toEqual([]);
    await tap('go posta');
    await tap('select conversation');
    expect(pushes()).toEqual(['PUSH /c/conv-a', 'PUSH /c/conv-a']);
  });

  it.each([
    ['discuss its conversation', 'conv-card', undefined],
    ['discuss anew', 'conv-new', 'about this card'],
  ])('%s from the board, in one entry', async (control, id, draft) => {
    const { router, pushes } = cockpit();
    await tap('go board');
    await tap(control);
    expect(pushes()).toEqual(['PUSH /', `PUSH /c/${id}`]);
    expect((await screen.findByTestId('chat')).textContent).toBe(JSON.stringify([id, draft]));
    await back(router);
    expect(page()).toBe('board');
  });

  it.each([
    ['remind there', '/c/conv-follow'],
    ['remind anew', '/c/conv-new'],
  ])('%s prepares a reminder in one entry', async (control, path) => {
    const { pushes } = cockpit('/c/before');
    await tap(control);
    expect(pushes()).toEqual([`PUSH ${path}`]);
    expect((await screen.findByTestId('chat')).textContent).toContain('remind them');
  });

  it('follows a tapped notification in one entry', async () => {
    const { router, pushes } = cockpit();
    await tap('go posta');
    await act(async () => {
      worker.dispatchEvent(
        new MessageEvent('message', { data: { type: 'aura:open', path: '/c/told?from=push' } }),
      );
      await Promise.resolve();
    });
    expect(pushes()).toEqual(['PUSH /', 'PUSH /c/told?from=push']);
    await back(router);
    expect(page()).toBe('posta');
  });

  it('brings the chat forward for packed pins, in one entry, and adds none from the chat', async () => {
    const { pushes } = cockpit('/c/before');
    await screen.findByTestId('chat');
    act(() => me.packPins?.('pinned'));
    expect(pushes()).toEqual([]);
    await tap('go posta');
    await act(async () => {
      me.packPins?.('pinned again');
      await Promise.resolve();
    });
    expect(pushes()).toEqual(['PUSH /c/before', 'PUSH /c/before']);
    expect(page()).toBe('chat');
  });

  it('follows a tapped notification into Documents', async () => {
    const { pushes } = cockpit();
    await act(async () => {
      worker.dispatchEvent(
        new MessageEvent('message', {
          data: { type: 'aura:open', path: '/documents/library?q=a' },
        }),
      );
      await Promise.resolve();
    });
    expect(pushes()).toEqual(['PUSH /documents/library?q=a']);
    expect(page()).toBe('documents');
  });

  it('keeps the chat’s page on the first message of a new conversation', async () => {
    const { router } = cockpit();
    await tap('send first message');
    expect(router.state.location.pathname).toBe('/c/conv-new');
    expect(router.state.location.state).toEqual({ surface: 'chat' });
  });

  it('stays on the page shown when the open conversation is deleted', async () => {
    const { router, moves } = cockpit('/c/before');
    await tap('go posta');
    await tap('delete open conversation');
    expect(moves.slice(-2)).toEqual(['REPLACE /', 'REPLACE /']);
    expect(router.state.location.state).toEqual({ surface: 'posta' });
    expect(page()).toBe('posta');
  });

  // A reload on a conversation's address: the entry says Posta, the address says chat.
  it('stays on Posta when the open conversation is deleted after a reload there', async () => {
    const { router } = cockpit({ pathname: '/c/abc', state: { surface: 'posta' } });
    await tap('delete open conversation');
    expect(router.state.location.pathname).toBe('/');
    expect(page()).toBe('posta');
  });

  function holdCreation() {
    let answer: (conv: { ID: string }) => void = () => undefined;
    me.create = () =>
      new Promise<{ ID: string }>((resolve) => {
        answer = resolve;
      });
    return () =>
      act(async () => {
        answer({ ID: 'conv-new' });
        await Promise.resolve();
      });
  }

  it.each(['posta', 'documents'])(
    'leaves the person on %s when their new conversation is made after they left the chat',
    async (other) => {
      const create = holdCreation();
      const { router } = cockpit();
      await tap('send first message');
      await tap(`go ${other}`);
      await create();
      expect(page()).toBe(other);
      expect(router.state.location.pathname).toBe(
        other === 'documents' ? '/documents' : '/c/conv-new',
      );
    },
  );

  it('keeps the page chosen while a deletion was on its way to the server', async () => {
    const { router, moves } = cockpit('/c/before');
    await tap('confirm the deletion');
    await tap('go posta');
    await act(async () => {
      me.confirmDelete?.();
      await Promise.resolve();
    });
    expect(moves.slice(-2)).toEqual(['REPLACE /', 'REPLACE /']);
    expect(router.state.location.state).toEqual({ surface: 'posta' });
    expect(page()).toBe('posta');
  });

  it('leaves Documents alone when the conversation made behind it is deleted', async () => {
    const create = holdCreation();
    const { router, moves } = cockpit();
    await tap('send first message');
    await tap('go documents');
    await create();
    const before = moves.length;
    await tap('delete open conversation');
    expect(moves).toHaveLength(before);
    expect(router.state.location.pathname).toBe('/documents');
  });

  async function answerCapabilities() {
    await act(async () => {
      me.loading = false;
      me.answered.forEach((answer) => {
        answer();
      });
      await Promise.resolve();
    });
  }

  it.each([
    ['an admin', true, 'governance'],
    ['a member', false, 'chat'],
  ])(
    'shows %s the page’s loading line until it is known who they are',
    async (_who, isAdmin, ends) => {
      me.isAdmin = isAdmin;
      me.loading = true;
      localStorage.setItem('aura.shell.surface', 'governance');
      cockpit({ pathname: '/', state: { surface: 'governance' } });
      expect(await screen.findByText(i18n.t('governance.loading'))).toBeTruthy();
      expect(me.chat).not.toHaveBeenCalled();
      expect(me.governance).not.toHaveBeenCalled();
      expect(localStorage.getItem('aura.shell.surface')).toBe('governance');

      await answerCapabilities();
      await act(() => Promise.resolve());
      expect(page()).toBe(ends);
      expect(me.governance.mock.calls.length > 0).toBe(isAdmin);
      expect(me.chat.mock.calls.length > 0).toBe(!isAdmin);
    },
  );

  it.each(['/?settings=mail', '/?onboarding=1'])(
    'cleans %s without adding an entry, under StrictMode too',
    async (link) => {
      const { router, pushes } = cockpit(link, true);
      await act(() => Promise.resolve());
      expect(router.state.location.search).toBe('');
      expect(router.state.location.state).toEqual({
        surface: link.includes('settings') ? 'settings' : 'chat',
      });
      expect(pushes()).toEqual([]);
    },
  );

  it('opens no admin page for a member, from the history or from storage', async () => {
    me.isAdmin = false;
    localStorage.setItem('aura.shell.surface', 'governance');
    cockpit({ pathname: '/', state: { surface: 'governance' } });
    expect((await screen.findByTestId('chat')).textContent).toBeTruthy();
    expect(page()).toBe('chat');
    expect(me.governance).not.toHaveBeenCalled();
  });
});
