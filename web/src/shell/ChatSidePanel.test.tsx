import type { ReactNode } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router';
import '../i18n/i18n';
import { artifactFrom, seededClient } from '../test/htmlArtifactVersions';
import { SidePanelDrawer, SidePanelResizable } from './ChatSidePanel';
import type { SidePanelTenant } from './useSidePanel';

vi.mock('../chat/attachments/api', () => ({
  listThreadAssets: vi.fn(() => Promise.resolve([])),
}));
vi.mock('../chat/artifacts/ArtifactsPanel', () => ({
  ArtifactsPanel: () => <div data-testid="artifacts-panel" />,
}));
const panels = vi.hoisted(() => [] as Record<string, unknown>[]);
vi.mock('@/components/ui/resizable', () => ({
  ResizableHandle: () => null,
  ResizablePanel: ({ children, ...props }: { children: ReactNode }) => {
    panels.push(props);
    return <div>{children}</div>;
  },
}));
vi.mock('../chat/artifacts/HtmlArtifactViewer', () => import('../test/htmlArtifactViewerStub'));
vi.mock('../chat/workers/WorkerPane', () => ({
  WorkerPane: () => <div data-testid="worker-pane" />,
}));

class FakeEventSource {
  static opened: FakeEventSource[] = [];
  closed = false;
  constructor(readonly url: string) {
    FakeEventSource.opened.push(this);
  }
  addEventListener(): void {
    return undefined;
  }
  removeEventListener(): void {
    return undefined;
  }
  close() {
    this.closed = true;
  }
}

const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });

function drawer(
  tenant: SidePanelTenant | null,
  open = true,
  onClose = vi.fn(),
  onShowList = vi.fn(),
) {
  return (
    <QueryClientProvider client={queryClient}>
      <SidePanelDrawer
        open={open}
        tenant={tenant}
        conversationId="conv-1"
        onClose={onClose}
        onOpenBoard={vi.fn()}
        onShowList={onShowList}
      />
    </QueryClientProvider>
  );
}

const BROWSER: SidePanelTenant = { kind: 'browser', session: 'default', epoch: 1 };

describe('SidePanelDrawer browser tenant', () => {
  beforeEach(() => {
    FakeEventSource.opened = [];
    vi.stubGlobal('EventSource', FakeEventSource);
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('mounts the live view while the browser is shown, one stream', () => {
    render(drawer(BROWSER));
    expect(FakeEventSource.opened.map((s) => s.url)).toEqual([
      '/api/browser/sessions/default/stream',
    ]);
    expect(screen.getByRole('dialog', { name: 'Live browser' })).toBeTruthy();
  });

  it('closes the stream when another tenant replaces the browser, and opens one for the next', async () => {
    const { rerender } = render(drawer(BROWSER));
    const [first] = FakeEventSource.opened;

    rerender(drawer({ kind: 'list' }));
    await screen.findByTestId('artifacts-panel');
    expect(first?.closed).toBe(true);
    expect(FakeEventSource.opened).toHaveLength(1);

    rerender(drawer({ kind: 'browser', session: 'bank', epoch: 2 }));
    await waitFor(() => {
      expect(FakeEventSource.opened).toHaveLength(2);
    });
    expect(FakeEventSource.opened[1]?.url).toBe('/api/browser/sessions/bank/stream');
    expect(FakeEventSource.opened[1]?.closed).toBe(false);
  });

  it('opens one stream per session when the browser moves to another session', () => {
    const { rerender } = render(drawer(BROWSER));
    rerender(drawer({ kind: 'browser', session: 'bank', epoch: 2 }));
    expect(FakeEventSource.opened.map((s) => [s.url, s.closed])).toEqual([
      ['/api/browser/sessions/default/stream', true],
      ['/api/browser/sessions/bank/stream', false],
    ]);
  });

  it('remounts the view on an epoch bump: the old stream closes and exactly one new one opens', () => {
    const { rerender } = render(drawer(BROWSER));
    rerender(drawer({ ...BROWSER, epoch: 2 }));
    expect(FakeEventSource.opened.map((s) => [s.url, s.closed])).toEqual([
      ['/api/browser/sessions/default/stream', true],
      ['/api/browser/sessions/default/stream', false],
    ]);
    rerender(drawer({ ...BROWSER, epoch: 2 }));
    expect(FakeEventSource.opened).toHaveLength(2);
  });

  it('has one header: the view carries the close control', () => {
    render(drawer(BROWSER));
    expect(screen.getAllByRole('heading', { name: 'Live browser' })).toHaveLength(1);
    expect(screen.getByRole('button', { name: 'Close the browser panel' })).toBeTruthy();
  });

  it('leaves no stream open once the slot is empty or the drawer closed', () => {
    const { rerender } = render(drawer(BROWSER));
    rerender(drawer(null));
    expect(FakeEventSource.opened.every((s) => s.closed)).toBe(true);
    rerender(drawer(BROWSER));
    rerender(drawer(BROWSER, false));
    expect(FakeEventSource.opened.every((s) => s.closed)).toBe(true);
    expect(FakeEventSource.opened).toHaveLength(2);
  });
});

describe('SidePanelDrawer on a phone', () => {
  const PHONE = { footer: null };
  const panel = (tenant: SidePanelTenant, phone?: { readonly footer: ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <SidePanelDrawer
          open
          tenant={tenant}
          conversationId="conv-1"
          onClose={vi.fn()}
          onOpenBoard={vi.fn()}
          onShowList={vi.fn()}
          {...(phone === undefined ? {} : { phone })}
        />
      </MemoryRouter>
    </QueryClientProvider>
  );
  const handle = () => screen.queryByTestId('sheet-handle');
  const classes = () => screen.getByRole('dialog').className.split(' ');

  it.each([
    ['the activity', { kind: 'activity' }, 'h-[85dvh]'],
    ['the artifact list', { kind: 'list' }, 'max-h-[85dvh]'],
  ] as const)('shows %s as a sheet from the bottom', (_, tenant, height) => {
    render(panel(tenant, PHONE));
    expect(handle()).not.toBeNull();
    expect(classes()).toContain(height);
  });

  it.each([
    ['one artifact', artifactFrom('list')],
    ['a worker', { kind: 'worker', childId: 'w1' } as const],
  ])('shows %s as a full page from the right', (_, tenant) => {
    render(panel(tenant, PHONE));
    expect(handle()).toBeNull();
    expect(classes()).toEqual(expect.arrayContaining(['right-0', 'w-full']));
  });

  it('turns the same drawer from the list into the artifact, never two', () => {
    const { rerender } = render(panel({ kind: 'list' }, PHONE));
    rerender(panel(artifactFrom('list'), PHONE));
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(handle()).toBeNull();
    rerender(panel({ kind: 'list' }, PHONE));
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(handle()).not.toBeNull();
  });

  // The list and the activity carry their own title and close.
  it('gives the list one header as a sheet, and the drawer’s off a phone', () => {
    const { unmount } = render(panel({ kind: 'list' }, PHONE));
    expect(within(screen.getByRole('dialog')).queryByRole('heading')).toBeNull();
    unmount();

    render(panel({ kind: 'list' }));
    expect(within(screen.getByRole('dialog')).getByRole('heading').textContent).toBe('Artifacts');
  });

  it.each([
    ['the list', { kind: 'list' } as const],
    ['a worker', { kind: 'worker', childId: 'w1' } as const],
  ])('keeps %s the narrow right drawer off a phone', (_, tenant) => {
    render(panel(tenant));
    expect(handle()).toBeNull();
    expect(classes()).toEqual(expect.arrayContaining(['right-0', 'w-[min(22rem,88vw)]']));
  });
});

describe('SidePanelDrawer artifact tenant', () => {
  it('renders wide with the view carrying the close, and re-keys per asset', async () => {
    const { rerender } = render(drawer(artifactFrom('chat')));
    await screen.findByTestId('viewer-html-1');
    expect(screen.getByRole('dialog', { name: 'kpi.html' })).toBeTruthy();
    expect(screen.queryAllByRole('heading', { name: 'kpi.html' })).toHaveLength(0);
    rerender(drawer({ ...artifactFrom('chat'), assetId: 'html-2' }));
    await screen.findByTestId('viewer-html-2');
    expect(screen.queryByTestId('viewer-html-1')).toBeNull();
  });

  it('closing an artifact opened from the list shows the list again', async () => {
    const onClose = vi.fn();
    const onShowList = vi.fn();
    render(drawer(artifactFrom('list'), true, onClose, onShowList));
    fireEvent.click(await screen.findByTestId('viewer-html-1'));
    expect(onShowList).toHaveBeenCalledOnce();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('Escape on an artifact opened from the list shows the list again', async () => {
    const onClose = vi.fn();
    const onShowList = vi.fn();
    render(drawer(artifactFrom('list'), true, onClose, onShowList));
    await screen.findByTestId('viewer-html-1');
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(onShowList).toHaveBeenCalledOnce();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('a backdrop tap on an artifact opened from the list shows the list again', async () => {
    const onClose = vi.fn();
    const onShowList = vi.fn();
    render(drawer(artifactFrom('list'), true, onClose, onShowList));
    await screen.findByTestId('viewer-html-1');
    fireEvent.click(screen.getByRole('button', { name: 'Close panel' }));
    expect(onShowList).toHaveBeenCalledOnce();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('Escape on an artifact opened from the chat empties the slot', async () => {
    const onClose = vi.fn();
    const onShowList = vi.fn();
    render(drawer(artifactFrom('chat'), true, onClose, onShowList));
    await screen.findByTestId('viewer-html-1');
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(onClose).toHaveBeenCalledWith('explicit');
    expect(onShowList).not.toHaveBeenCalled();
  });

  it('closing an artifact opened from the chat empties the slot', async () => {
    const onClose = vi.fn();
    const onShowList = vi.fn();
    render(drawer(artifactFrom('chat'), true, onClose, onShowList));
    fireEvent.click(await screen.findByTestId('viewer-html-1'));
    expect(onClose).toHaveBeenCalledWith('explicit');
    expect(onShowList).not.toHaveBeenCalled();
  });
});

describe('SidePanelResizable artifact tenant', () => {
  it('renders the artifact panel at 50% with a 24rem floor', async () => {
    panels.length = 0;
    render(
      <QueryClientProvider client={queryClient}>
        <SidePanelResizable
          tenant={artifactFrom('chat')}
          conversationId="conv-1"
          onClose={vi.fn()}
          onOpenBoard={vi.fn()}
          onShowList={vi.fn()}
        />
      </QueryClientProvider>,
    );
    await screen.findByTestId('viewer-html-1');
    expect(panels).toEqual([
      expect.objectContaining({ id: 'chat-artifact', defaultSize: '50%', minSize: '24rem' }),
    ]);
    expect(panels[0]).not.toHaveProperty('groupResizeBehavior');
  });
});

describe('the version stepper in both renderings', () => {
  it('shows in the desktop panel', async () => {
    render(
      <QueryClientProvider client={seededClient()}>
        <SidePanelResizable
          tenant={artifactFrom('chat')}
          conversationId="conv-1"
          onClose={vi.fn()}
          onOpenBoard={vi.fn()}
          onShowList={vi.fn()}
        />
      </QueryClientProvider>,
    );
    expect(await screen.findByText('v2 of 2')).toBeTruthy();
  });

  it('shows in the drawer', async () => {
    render(
      <QueryClientProvider client={seededClient()}>
        <SidePanelDrawer
          open
          tenant={artifactFrom('chat')}
          conversationId="conv-1"
          onClose={vi.fn()}
          onOpenBoard={vi.fn()}
          onShowList={vi.fn()}
        />
      </QueryClientProvider>,
    );
    expect(await screen.findByText('v2 of 2')).toBeTruthy();
  });
});

describe('the desktop artifact panel focus and Escape', () => {
  const steps = seededClient(3);
  function desktop(
    tenant: SidePanelTenant | null,
    onClose = vi.fn(),
    onShowList = vi.fn(),
    client = queryClient,
  ) {
    return (
      <QueryClientProvider client={client}>
        <button type="button">opener</button>
        <input aria-label="composer" />
        {tenant !== null && (
          <SidePanelResizable
            tenant={tenant}
            conversationId="conv-1"
            onClose={onClose}
            onOpenBoard={vi.fn()}
            onShowList={onShowList}
          />
        )}
      </QueryClientProvider>
    );
  }
  const panel = () => screen.getByRole('complementary', { name: 'kpi.html' });
  const opener = () => screen.getByRole('button', { name: 'opener' });

  it('moves focus into the panel when the artifact opens', async () => {
    const { rerender } = render(desktop(null));
    opener().focus();
    rerender(desktop(artifactFrom('chat')));
    await screen.findByTestId('viewer-html-1');
    expect(document.activeElement).toBe(panel());
  });

  it('Escape inside the panel closes it by the rule of the close button', async () => {
    const onClose = vi.fn();
    const onShowList = vi.fn();
    const { rerender } = render(desktop(artifactFrom('chat'), onClose, onShowList));
    fireEvent.keyDown(await screen.findByTestId('viewer-html-1'), { key: 'Escape' });
    expect(onClose).toHaveBeenCalledOnce();
    expect(onShowList).not.toHaveBeenCalled();

    onClose.mockClear();
    rerender(desktop(artifactFrom('list'), onClose, onShowList));
    fireEvent.keyDown(await screen.findByTestId('viewer-html-1'), { key: 'Escape' });
    expect(onShowList).toHaveBeenCalledOnce();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('Escape outside the panel does nothing', async () => {
    const onClose = vi.fn();
    const onShowList = vi.fn();
    render(desktop(artifactFrom('list'), onClose, onShowList));
    await screen.findByTestId('viewer-html-1');
    fireEvent.keyDown(opener(), { key: 'Escape' });
    expect(onClose).not.toHaveBeenCalled();
    expect(onShowList).not.toHaveBeenCalled();
  });

  it('gives focus back to the opener when the artifact closes', async () => {
    const { rerender } = render(desktop(null));
    opener().focus();
    rerender(desktop(artifactFrom('chat')));
    await screen.findByTestId('viewer-html-1');
    expect(document.activeElement).toBe(panel());
    rerender(desktop(null));
    expect(document.activeElement).toBe(opener());
  });

  it('keeps the first opener, and a step leaves focus on the pressed button inside the panel', async () => {
    const onClose = vi.fn();
    const at = (n: number) => ({ ...artifactFrom('chat'), assetId: `html-${String(n)}` });
    const { rerender } = render(desktop(null, onClose, vi.fn(), steps));
    opener().focus();
    rerender(desktop(at(0), onClose, vi.fn(), steps));
    const next = await screen.findByRole('button', { name: 'Next version' });
    next.focus();
    rerender(desktop(at(1), onClose, vi.fn(), steps));
    await screen.findByTestId('viewer-html-1');
    const pressed = screen.getByRole('button', { name: 'Next version' });
    expect(pressed).not.toBe(next);
    expect(document.activeElement).toBe(pressed);
    expect(panel().contains(document.activeElement)).toBe(true);
    fireEvent.keyDown(pressed, { key: 'Escape' });
    expect(onClose).toHaveBeenCalledOnce();
    rerender(desktop(null, onClose, vi.fn(), steps));
    expect(document.activeElement).toBe(opener());
  });

  it('falls back to the view root when the pressed step button is now disabled', async () => {
    const at = (n: number) => ({ ...artifactFrom('chat'), assetId: `html-${String(n)}` });
    const { rerender } = render(desktop(at(1), vi.fn(), vi.fn(), steps));
    (await screen.findByRole('button', { name: 'Next version' })).focus();
    rerender(desktop(at(2), vi.fn(), vi.fn(), steps));
    await screen.findByTestId('viewer-html-2');
    expect(document.activeElement).toBe(panel().querySelector('[tabindex="-1"]'));
  });

  it('a follow while the operator types in the composer leaves focus there', async () => {
    const at = (n: number) => ({ ...artifactFrom('chat'), assetId: `html-${String(n)}` });
    const { rerender } = render(desktop(at(1), vi.fn(), vi.fn(), steps));
    await screen.findByTestId('viewer-html-1');
    screen.getByRole('textbox', { name: 'composer' }).focus();
    rerender(desktop(at(2), vi.fn(), vi.fn(), steps));
    await screen.findByTestId('viewer-html-2');
    expect(document.activeElement).toBe(screen.getByRole('textbox', { name: 'composer' }));
  });

  it('a tenant swap leaves focus where the operator put it', async () => {
    const { rerender } = render(desktop(null));
    opener().focus();
    rerender(desktop(artifactFrom('chat')));
    await screen.findByTestId('viewer-html-1');
    screen.getByRole('textbox', { name: 'composer' }).focus();
    rerender(desktop({ kind: 'list' }));
    await screen.findByTestId('artifacts-panel');
    expect(document.activeElement).toBe(screen.getByRole('textbox', { name: 'composer' }));
  });
});

describe('the held close while pins are unsent', () => {
  const pick = {
    source: 'aura-annotate',
    type: 'pick',
    kind: 'element',
    selector: '#kpi',
    tag: 'h2',
    text: 'Ordini',
    rect: { x: 0, y: 0, width: 100, height: 20 },
  };
  const held = () => screen.queryByText('You have 1 unsent pin: repeat to discard it.');
  const comment = () => screen.getByRole('button', { name: 'Comment' });
  // Leaves comment mode, where Escape is the panel's close (in comment mode it ends the mode).
  async function pin() {
    fireEvent.click(await screen.findByRole('button', { name: 'Comment' }));
    act(() => {
      window.dispatchEvent(
        new MessageEvent('message', {
          data: pick,
          source: screen.getByTitle<HTMLIFrameElement>('artifact frame').contentWindow,
        }),
      );
    });
    await screen.findByRole('textbox', { name: 'Note for pin 1' });
    fireEvent.click(comment());
  }
  const routes: [string, boolean, () => void][] = [
    ['the ✕', false, () => fireEvent.click(screen.getByTestId('viewer-html-1'))],
    [
      'desktop Escape',
      false,
      () => fireEvent.keyDown(screen.getByTestId('viewer-html-1'), { key: 'Escape' }),
    ],
    ['drawer Escape', true, () => fireEvent.keyDown(document, { key: 'Escape' })],
    [
      'the drawer backdrop',
      true,
      () => fireEvent.click(screen.getByRole('button', { name: 'Close panel' })),
    ],
    ['the drawer ✕', true, () => fireEvent.click(screen.getByTestId('viewer-html-1'))],
  ];
  const mount = (inDrawer: boolean, onClose: () => void) => (
    <QueryClientProvider client={seededClient()}>
      {inDrawer ? (
        <SidePanelDrawer
          open
          tenant={artifactFrom('chat')}
          conversationId="conv-1"
          onClose={onClose}
          onOpenBoard={vi.fn()}
          onShowList={vi.fn()}
        />
      ) : (
        <SidePanelResizable
          tenant={artifactFrom('chat')}
          conversationId="conv-1"
          onClose={onClose}
          onOpenBoard={vi.fn()}
          onShowList={vi.fn()}
        />
      )}
    </QueryClientProvider>
  );

  it.each(routes)(
    'holds the first close from %s, the second closes',
    async (_name, inDrawer, close) => {
      const onClose = vi.fn();
      render(mount(inDrawer, onClose));
      await pin();
      close();
      expect(onClose).not.toHaveBeenCalled();
      expect(held()).toBeTruthy();
      close();
      expect(onClose).toHaveBeenCalledOnce();
    },
  );

  it.each([
    ['the desktop panel', false],
    ['the drawer', true],
  ])('Escape right after Comment in %s ends comment mode, not the panel', async (_n, inDrawer) => {
    const onClose = vi.fn();
    render(mount(inDrawer, onClose));
    fireEvent.click(await screen.findByRole('button', { name: 'Comment' }));
    fireEvent.keyDown(comment(), { key: 'Escape' });
    expect(onClose).not.toHaveBeenCalled();
    expect(comment().getAttribute('aria-pressed')).toBe('false');
    fireEvent.keyDown(comment(), { key: 'Escape' });
    expect(onClose).toHaveBeenCalledOnce();
  });

  it.each([
    ['the desktop panel', false],
    ['the drawer', true],
  ])('Escape out of comment mode in %s holds the close of unsent pins', async (_n, inDrawer) => {
    const onClose = vi.fn();
    render(mount(inDrawer, onClose));
    await pin();
    fireEvent.click(comment());
    fireEvent.keyDown(comment(), { key: 'Escape' });
    expect(held()).toBeNull();
    fireEvent.keyDown(comment(), { key: 'Escape' });
    expect(onClose).not.toHaveBeenCalled();
    expect(held()).toBeTruthy();
    fireEvent.keyDown(comment(), { key: 'Escape' });
    expect(onClose).toHaveBeenCalledOnce();
  });

  it.each(routes)('closes at once from %s with no pins', async (_name, inDrawer, close) => {
    const onClose = vi.fn();
    render(mount(inDrawer, onClose));
    await screen.findByTestId('viewer-html-1');
    close();
    expect(onClose).toHaveBeenCalledOnce();
  });

  // useSidePanel empties the slot on a conversation change (useSidePanel.test).
  it.each([
    ['another tenant', { kind: 'list' } as const],
    ['a conversation change', null],
  ])('discards the pins unasked when %s replaces the artifact', async (_name, next) => {
    const onClose = vi.fn();
    const client = seededClient();
    const drawerWith = (tenant: SidePanelTenant | null) => (
      <QueryClientProvider client={client}>
        <SidePanelDrawer
          open
          tenant={tenant}
          conversationId="conv-1"
          onClose={onClose}
          onOpenBoard={vi.fn()}
          onShowList={vi.fn()}
        />
      </QueryClientProvider>
    );
    const { rerender } = render(drawerWith(artifactFrom('chat')));
    await pin();
    rerender(drawerWith(next));
    expect(held()).toBeNull();
    expect(screen.queryByRole('textbox', { name: 'Note for pin 1' })).toBeNull();

    rerender(drawerWith(artifactFrom('chat')));
    await screen.findByTestId('viewer-html-1');
    expect(screen.queryByRole('textbox', { name: 'Note for pin 1' })).toBeNull();
    // Nothing is left to lose: the close is not held.
    fireEvent.click(screen.getByTestId('viewer-html-1'));
    expect(onClose).toHaveBeenCalledOnce();
  });
});
