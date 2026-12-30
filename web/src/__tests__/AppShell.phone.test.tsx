import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { AppShell } from '../AppShell';
import '../i18n/i18n';
import { PHONE_QUERY } from '../shell/breakpoints';
import { useSidePanelSlot, type SidePanelSlot } from '../shell/sidePanelContext';
import { htmlVersions } from '../test/htmlArtifactVersions';
import { switchableMatchMedia } from '../test/mediaQuery';
import { useWatchWorker, type WorkerWatchController } from '../chat/workers/workerWatchControls';
import { closeRequest, liveWatchers, stubCloseWatcher } from '../shell/__tests__/closeWatcherStub';

// The shell below 48rem: one bar, its two sheets, and what the chat publishes once it is gone.

// The slot the chat sees is how a chat card opens an artifact in the side panel.
let chatSlot: SidePanelSlot | null = null;
let watchWorker: WorkerWatchController['watchWorker'] = () => undefined;
vi.mock('../chat/ExternalStoreChat', () => ({
  ExternalStoreChat: () => {
    chatSlot = useSidePanelSlot();
    ({ watchWorker } = useWatchWorker());
    return <textarea aria-label="composer" />;
  },
}));
vi.mock('../chat/workers/WorkerPane', () => ({ WorkerPane: () => <div>worker pane</div> }));
vi.mock('../browserLive/BrowserLiveView', () => ({
  BrowserLiveView: () => <div>browser view</div>,
}));
vi.mock('../chat/artifacts/HtmlArtifactViewer', () => import('../test/htmlArtifactViewerStub'));
vi.mock('../chat/attachments/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../chat/attachments/api')>()),
  listThreadAssets: vi.fn(() => Promise.resolve(htmlVersions(2))),
}));
vi.mock('../onboarding/onboardingApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../onboarding/onboardingApi')>()),
  fetchOnboardingStatus: vi.fn(() =>
    Promise.resolve({ required: false, completed: true, skipped: false, routeRequired: false }),
  ),
}));
vi.mock('../documents/DocumentsSurface', () => ({ default: () => <div>documents page</div> }));
vi.mock('../board/BoardWorkspace', () => ({ default: () => <div>board page</div> }));
vi.mock('../crm/CRMWorkspace', () => ({ default: () => <div>crm page</div> }));
vi.mock('../studio/StudioWorkspace', () => ({ default: () => <div>studio page</div> }));
vi.mock('../graph/GraphExplorer', () => ({ default: () => <div>graph page</div> }));
vi.mock('../governance/GovernanceWorkspace', () => ({ default: () => <div>governance page</div> }));
vi.mock('../settings/SettingsWorkspace', () => ({ default: () => <div>settings page</div> }));

const server = { liveRunId: '', approvals: 0, asking: 'c1', kind: 'chat' };
let media: ReturnType<typeof switchableMatchMedia>;

/** The server's list always has the main chat, made on its first read. */
const mainRow = {
  ID: 'main-1',
  Title: 'Aura',
  TitleSet: true,
  Status: 'active',
  Kind: 'main',
  CreatedAt: '2026-12-23T00:00:00Z',
};

const conversation = () => ({
  ID: 'c1',
  Title: 'Offerta quadri',
  TitleSet: true,
  Status: 'active',
  Kind: server.kind,
  CreatedAt: '2026-12-23T00:00:00Z',
  TotalInputTokens: 0,
  TotalOutputTokens: 0,
  TotalCachedTokens: 0,
  TotalCostUSD: 0,
  ...(server.liveRunId === '' ? {} : { live_run_id: server.liveRunId }),
});

beforeEach(() => {
  localStorage.clear();
  server.liveRunId = '';
  server.approvals = 0;
  server.asking = 'c1';
  server.kind = 'chat';
  media = switchableMatchMedia(true, PHONE_QUERY);
  vi.stubGlobal('matchMedia', media.matchMedia);
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = new URL(input instanceof Request ? input.url : String(input), 'http://cockpit');
      const routes: Record<string, unknown> = {
        '/api/me': { identity_id: 'local', capabilities: ['identity.create', 'agent.run'] },
        '/api/conversations': server.kind === 'main' ? [conversation()] : [mainRow, conversation()],
        '/api/conversations/c1': conversation(),
        '/api/approvals': Array.from({ length: server.approvals }, (_, i) => ({
          token: `t${String(i)}`,
          conversation_id: server.asking,
          kind: 'input',
          question: 'q',
          priority: 0,
        })),
        '/api/conversations/c2': { ...conversation(), ID: 'c2', Title: 'Altra' },
        '/api/conversations/c1/rot-events': [],
        '/api/conversations/c2/rot-events': [],
        '/api/activity': { timeZone: 'UTC', upcoming: [], days: [] },
        '/api/approvals/grants': [],
        '/api/message-drafts/pending': [],
        '/api/mail-follows': [],
        '/api/voice/capabilities': { tts: true, stt: true },
      };
      const body = routes[url.pathname] ?? { ok: true, ready: true, deps: {} };
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
    }),
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function open(entry = '/c/c1') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const shell = <AppShell />;
  const routes = [
    { path: '/c/:id', element: shell },
    { path: '/*', element: shell },
  ];
  const router = createMemoryRouter(routes, {
    initialEntries: [entry],
  });
  const view = render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { ...view, router, client };
}

const titleButton = () => screen.findByRole('button', { name: /Offerta quadri.*actions/ });
const heading = () => screen.getByRole('heading', { level: 1 });
const presence = () => screen.getByTestId('agent-presence').getAttribute('data-state');
const drawer = () => screen.getByRole('dialog', { name: 'Aura' });

async function goTo(name: string) {
  fireEvent.click(screen.getByRole('button', { name: 'Menu' }));
  const pages = within(drawer()).getByRole('navigation', { name: 'Modes' });
  const direct = within(pages).queryByRole('button', { name });
  if (direct !== null) {
    fireEvent.click(direct);
    return;
  }
  fireEvent.click(within(drawer()).getByRole('button', { name: 'More' }));
  expect(screen.queryByRole('dialog', { name: 'Aura' })).toBeNull();
  fireEvent.click(
    await within(screen.getByRole('dialog', { name: 'More' })).findByRole('button', { name }),
  );
}

describe('AppShell on a phone', () => {
  it('has one bar with the conversation’s title and no header, controls or cost line', async () => {
    const { container } = open();
    expect(await titleButton()).toBeTruthy();
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    expect(container.querySelector('.shell-header')).toBeNull();
    expect(container.querySelector('[data-chat-workspace-controls]')).toBeNull();
    expect(screen.queryByRole('contentinfo')).toBeNull();
    expect(container.querySelector('.shell-bottom-dock')).not.toBeNull();
  });

  it.each([
    ['Mail', 'iframe[title="Mail"]'],
    ['Board', 'board page'],
    ['Documents', 'documents page'],
    ['CRM', 'crm page'],
    ['Studio', 'studio page'],
    ['Graph', 'graph page'],
    ['Tools', 'governance page'],
    ['Settings', 'settings page'],
  ])('has the bar once on %s, titled with it', async (name, content) => {
    const { container, router } = open();
    await titleButton();
    await goTo(name);
    await waitFor(() => {
      const found = content.startsWith('iframe')
        ? container.querySelector(content)
        : screen.queryByText(content);
      expect(found).not.toBeNull();
    });
    expect(screen.getAllByRole('heading', { level: 1 }).map((h) => h.textContent)).toEqual([name]);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(router.state.historyAction).toBe('PUSH');
  });

  it('leaves the bar to an open document, and has it again on the list', async () => {
    const { router } = open('/documents/document/d1');
    expect(await screen.findByText('documents page')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Menu' })).toBeNull();
    await act(() => router.navigate('/documents/library'));
    expect(screen.getByRole('button', { name: 'Menu' })).toBeTruthy();
  });

  it('lists seven pages and More in the drawer', async () => {
    open();
    await titleButton();
    fireEvent.click(screen.getByRole('button', { name: 'Menu' }));
    const pages = within(drawer()).getByRole('navigation', { name: 'Modes' });
    expect(
      within(pages)
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual(['Chat', 'Mail', 'Board', 'Documents', 'CRM', 'Studio', 'Graph']);
    expect(within(drawer()).getByRole('button', { name: 'More' })).toBeTruthy();
    expect(within(drawer()).queryByRole('button', { name: 'Close panel' })).toBeNull();
  });

  it('keeps the old drawer, with its header, from 48rem up', async () => {
    media.set(false);
    open();
    fireEvent.click(await screen.findByRole('button', { name: 'Open navigation' }));
    const nav = within(drawer()).getByRole('navigation', { name: 'Modes' });
    expect(within(nav).getAllByRole('button')).toHaveLength(9);
    expect(within(drawer()).getByRole('button', { name: 'Close panel' })).toBeTruthy();
    expect(within(drawer()).queryByRole('button', { name: 'Search conversations' })).toBeNull();
  });

  it('chooses a conversation from the drawer: it closes and makes one entry', async () => {
    const { router } = open('/c/c2');
    fireEvent.click(await screen.findByRole('button', { name: 'Menu' }));
    fireEvent.click(await within(drawer()).findByRole('button', { name: 'Offerta quadri' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(router.state.location.pathname).toBe('/c/c1');
    expect(router.state.historyAction).toBe('PUSH');
  });

  it('drops a selection and a search with the drawer across 48rem, and Back stays clean', async () => {
    stubCloseWatcher();
    open();
    await titleButton();
    fireEvent.click(screen.getByRole('button', { name: 'Menu' }));
    await within(drawer()).findByRole('button', { name: 'Offerta quadri' });
    fireEvent.click(within(drawer()).getByRole('button', { name: 'Search conversations' }));
    fireEvent.keyDown(within(drawer()).getByRole('button', { name: 'List options' }), {
      key: 'Enter',
    });
    fireEvent.click(screen.getByRole('menuitem', { name: 'Select conversations' }));
    expect(liveWatchers()).toHaveLength(3);
    act(() => {
      media.set(false);
    });
    // The drawer stays open with the wider window's content, and is all that Back holds.
    expect(liveWatchers()).toHaveLength(1);
    expect(within(drawer()).queryByRole('checkbox', { name: /Select all/ })).toBeNull();
    expect(within(drawer()).getByRole('button', { name: 'List options' })).toBeTruthy();
    act(() => {
      media.set(true);
    });
    expect(within(drawer()).getByRole('button', { name: 'New chat' })).toBeTruthy();
    expect(within(drawer()).queryByRole('searchbox')).toBeNull();
    act(() => {
      closeRequest();
    });
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('leaves a selection behind when a page is chosen', async () => {
    open();
    await titleButton();
    fireEvent.click(screen.getByRole('button', { name: 'Menu' }));
    await within(drawer()).findByRole('button', { name: 'Offerta quadri' });
    fireEvent.keyDown(within(drawer()).getByRole('button', { name: 'List options' }), {
      key: 'Enter',
    });
    fireEvent.click(screen.getByRole('menuitem', { name: 'Select conversations' }));
    fireEvent.click(within(drawer()).getByRole('button', { name: 'CRM' }));
    expect(await screen.findByText('crm page')).toBeTruthy();
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Menu' }));
    expect(within(drawer()).getByRole('button', { name: 'New chat' })).toBeTruthy();
  });

  it('opens Share once the conversation’s sheet has gone', async () => {
    open();
    fireEvent.click(await titleButton());
    const sheet = screen.getByRole('dialog', { name: 'Conversation actions' });
    fireEvent.click(within(sheet).getByRole('button', { name: 'Share conversation' }));
    expect(screen.queryByRole('dialog', { name: 'Conversation actions' })).toBeNull();
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
  });

  it('has no Share in the main chat’s sheet', async () => {
    server.kind = 'main';
    open();
    fireEvent.click(await titleButton());
    const sheet = screen.getByRole('dialog', { name: 'Conversation actions' });
    expect(await within(sheet).findByRole('button', { name: 'Artifacts' })).toBeTruthy();
    expect(within(sheet).queryByRole('button', { name: 'Share conversation' })).toBeNull();
  });

  it('leaves Back with Share alone once it has taken the sheet’s place', async () => {
    stubCloseWatcher();
    open();
    fireEvent.click(await titleButton());
    fireEvent.click(
      within(screen.getByRole('dialog', { name: 'Conversation actions' })).getByRole('button', {
        name: 'Share conversation',
      }),
    );
    expect(liveWatchers()).toHaveLength(1);
    act(() => {
      closeRequest();
    });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(await titleButton()).toBeTruthy();
  });

  it('drops Altro across 48rem too', async () => {
    open();
    await titleButton();
    fireEvent.click(screen.getByRole('button', { name: 'Menu' }));
    fireEvent.click(within(drawer()).getByRole('button', { name: 'More' }));
    act(() => {
      media.set(false);
    });
    act(() => {
      media.set(true);
    });
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('keeps the composer and its text, and drops the sheet, across 48rem', async () => {
    const { container } = open();
    const composer = await screen.findByRole('textbox', { name: 'composer' });
    fireEvent.change(composer, { target: { value: 'a draft' } });
    fireEvent.click(await titleButton());
    act(() => {
      media.set(false);
    });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(container.querySelector('.shell-header')).not.toBeNull();
    expect(container.querySelector('[data-chat-workspace-controls]')).not.toBeNull();
    expect(screen.getByRole('textbox', { name: 'composer' })).toBe(composer);
    act(() => {
      media.set(true);
    });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(composer).toHaveProperty('value', 'a draft');
  });

  it('opens Aura’s panel from the avatar', async () => {
    open();
    await titleButton();
    fireEvent.click(screen.getByRole('button', { name: 'Activity' }));
    expect(screen.getByRole('dialog', { name: 'Activity' })).toBeTruthy();
  });

  it('counts what waits on every page', async () => {
    server.approvals = 2;
    open();
    await goTo('CRM');
    expect(
      await screen.findByRole('button', { name: 'Activity, 2 decisions are waiting' }),
    ).toBeTruthy();
  });

  // c1 is the address CRM keeps: a link to it must still be an entry of its own.
  it.each(['c1', 'c2'])(
    'takes a panel row from CRM to the chat of %s, one entry, and Back returns',
    async (asking) => {
      server.approvals = 1;
      server.asking = asking;
      const { router, container } = open();
      await titleButton();
      await goTo('CRM');
      const page = () => container.querySelector('.aura-shell')?.getAttribute('data-surface');
      const before = router.state.location.key;
      fireEvent.click(
        await screen.findByRole('button', { name: 'Activity, 1 decision is waiting' }),
      );
      const panel = screen.getByRole('dialog', { name: 'Activity' });
      fireEvent.click(await within(panel).findByRole('link', { name: 'q' }));

      await waitFor(() => {
        expect(page()).toBe('chat');
      });
      expect(router.state.location.pathname).toBe(`/c/${asking}`);
      expect(router.state.historyAction).toBe('PUSH');
      expect(screen.queryByRole('dialog')).toBeNull();

      await act(() => router.navigate(-1));
      expect(page()).toBe('crm');
      expect(router.state.location.key).toBe(before);
    },
  );

  it('closes the panel when a tapped notification changes the page', async () => {
    const worker = new EventTarget();
    Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: worker });
    try {
      const { router } = open();
      await titleButton();
      fireEvent.click(screen.getByRole('button', { name: 'Activity' }));
      expect(screen.getByRole('dialog', { name: 'Activity' })).toBeTruthy();
      await act(async () => {
        worker.dispatchEvent(
          new MessageEvent('message', { data: { type: 'aura:open', path: '/c/c2' } }),
        );
        await Promise.resolve();
      });
      expect(router.state.location.pathname).toBe('/c/c2');
      expect(screen.queryByRole('dialog')).toBeNull();
    } finally {
      Reflect.deleteProperty(navigator, 'serviceWorker');
    }
  });

  // Each notice comes from a service worker the shell finds as it mounts.
  function openWithNotices() {
    const worker = new EventTarget();
    Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: worker });
    const view = open();
    return {
      ...view,
      tap: (path: string) =>
        act(async () => {
          worker.dispatchEvent(new MessageEvent('message', { data: { type: 'aura:open', path } }));
          await Promise.resolve();
        }),
    };
  }
  const openConversationSheet = () => {
    fireEvent.click(screen.getByRole('button', { name: /Offerta quadri.*actions/ }));
  };
  const openMore = () => {
    fireEvent.click(screen.getByRole('button', { name: 'Menu' }));
    fireEvent.click(within(drawer()).getByRole('button', { name: 'More' }));
  };
  const openShare = () => {
    openConversationSheet();
    fireEvent.click(screen.getByRole('button', { name: 'Share conversation' }));
  };

  it.each([
    ['the conversation’s sheet', openConversationSheet],
    ['Altro', openMore],
    ['Share', openShare],
  ])('drops %s when a notification opens another conversation', async (_, raise) => {
    try {
      const { router, tap } = openWithNotices();
      await titleButton();
      raise();
      expect(screen.getByRole('dialog')).toBeTruthy();
      await tap('/c/c2');
      expect(router.state.location.pathname).toBe('/c/c2');
      expect(screen.queryByRole('dialog')).toBeNull();
    } finally {
      Reflect.deleteProperty(navigator, 'serviceWorker');
    }
  });

  // The composer's sheet goes by what the slot says lies under it.
  it('ends the composer’s sheet for a notification to the same conversation', async () => {
    try {
      const { tap } = openWithNotices();
      await titleButton();
      const before = chatSlot?.coverKey;
      await tap('/c/c1');
      expect(chatSlot?.coverKey).not.toBe(before);
    } finally {
      Reflect.deleteProperty(navigator, 'serviceWorker');
    }
  });

  it('closes Share for a notification from 48rem up too', async () => {
    media.set(false);
    try {
      const { tap } = openWithNotices();
      fireEvent.click(await screen.findByRole('button', { name: 'Share conversation' }));
      expect(await screen.findByRole('dialog')).toBeTruthy();
      await tap('/c/c2');
      expect(screen.queryByRole('dialog')).toBeNull();
    } finally {
      Reflect.deleteProperty(navigator, 'serviceWorker');
    }
  });

  // The same conversation: another one drops a worker and a browser by itself.
  it.each([
    [
      'a worker',
      'worker pane',
      () => {
        watchWorker('w1', [{ child_id: 'w1', goal_index: 0, status: 'running' }]);
      },
    ],
    [
      'the browser',
      'browser view',
      () => {
        chatSlot?.openBrowser('default');
      },
    ],
  ])('closes %s for a notification', async (_, shown, raise) => {
    try {
      const { tap } = openWithNotices();
      await titleButton();
      act(() => {
        raise();
      });
      expect(await screen.findByText(shown)).toBeTruthy();
      await tap('/c/c1?from=push');
      expect(screen.queryByRole('dialog')).toBeNull();
    } finally {
      Reflect.deleteProperty(navigator, 'serviceWorker');
    }
  });

  it('keeps an artifact with unsent changes when a notification is tapped', async () => {
    const worker = new EventTarget();
    Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: worker });
    try {
      const { router } = open();
      await titleButton();
      act(() => {
        chatSlot?.openArtifact(
          { assetId: 'html-1', fileName: 'kpi.html', mimeType: 'text/html' },
          'chat',
        );
      });
      fireEvent.click(await screen.findByRole('button', { name: 'Change' }));
      act(() => {
        window.dispatchEvent(
          new MessageEvent('message', {
            data: {
              source: 'aura-annotate',
              type: 'pick',
              kind: 'element',
              selector: '#kpi',
              tag: 'h2',
              text: 'Orders',
              rect: { x: 0, y: 0, width: 100, height: 20 },
            },
            source: screen.getByTitle<HTMLIFrameElement>('artifact frame').contentWindow,
          }),
        );
      });
      await screen.findByRole('textbox', { name: 'Change to Title “Orders”' });
      await act(async () => {
        worker.dispatchEvent(
          new MessageEvent('message', { data: { type: 'aura:open', path: '/c/c1?from=push' } }),
        );
        await Promise.resolve();
      });
      expect(router.state.location.search).toBe('?from=push');
      expect(screen.getByRole('textbox', { name: 'Change to Title “Orders”' })).toBeTruthy();
    } finally {
      Reflect.deleteProperty(navigator, 'serviceWorker');
    }
  });

  it('lets one presence announce while the panel is open', async () => {
    open();
    await titleButton();
    const spoken = () =>
      screen
        .getAllByTestId('agent-presence')
        .filter((presence) => presence.querySelector('[role="status"]') !== null);
    expect(spoken()).toHaveLength(1);
    fireEvent.click(screen.getByRole('button', { name: 'Activity' }));
    expect(screen.getAllByTestId('agent-presence')).toHaveLength(2);
    expect(spoken().map((presence) => presence.dataset.variant)).toEqual(['panel']);
  });

  it('still says working on Documents, which drops the open conversation', async () => {
    server.liveRunId = 'r1';
    open();
    await titleButton();
    await goTo('Documents');
    await waitFor(() => {
      expect(presence()).toBe('working');
    });
  });

  it('says Aura is working from another page while the conversation’s run goes on', async () => {
    const { client } = open();
    await titleButton();
    expect(presence()).toBe('idle');
    // The run started after the chat read the conversation: leaving has to read it again.
    server.liveRunId = 'r1';
    await goTo('CRM');
    await waitFor(() => {
      expect(presence()).toBe('working');
    });
    expect(heading().textContent).toBe('CRM');

    server.liveRunId = '';
    await act(() => client.refetchQueries({ queryKey: ['conversation', 'c1'] }));
    await waitFor(() => {
      expect(presence()).toBe('idle');
    });
  });
});
