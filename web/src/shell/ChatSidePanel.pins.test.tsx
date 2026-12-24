import type { ReactNode } from 'react';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import '../i18n/i18n';
import { registerChatSender } from '../chat/composer/chatSender';
import { artifactFrom, seededClient } from '../test/htmlArtifactVersions';
import { mediaQueryList } from '../test/mediaQuery';
import { SidePanelDrawer, SidePanelResizable } from './ChatSidePanel';
import { SidePanelContext } from './sidePanelContext';
import { useSidePanel, type SidePanelTenant } from './useSidePanel';
import { useSurfaceRestore } from './useSurfaceRestore';

vi.mock('../chat/attachments/api', () => ({
  listThreadAssets: vi.fn(() => Promise.resolve([])),
}));
vi.mock('../chat/artifacts/ArtifactsPanel', () => ({ ArtifactsPanel: () => null }));
vi.mock('@/components/ui/resizable', () => ({
  ResizableHandle: () => null,
  ResizablePanel: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}));
vi.mock('../chat/artifacts/HtmlArtifactViewer', () => import('../test/htmlArtifactViewerStub'));

describe('the close with unsent changes', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  const pick = {
    source: 'aura-annotate',
    type: 'pick',
    kind: 'element',
    selector: '#kpi',
    tag: 'h2',
    text: 'Ordini',
    rect: { x: 0, y: 0, width: 100, height: 20 },
  };
  const change = () => screen.getByRole('button', { name: 'Change' });
  // Leaves the changes, where Escape is the panel's close (while changing it ends them).
  async function pin() {
    fireEvent.click(await screen.findByRole('button', { name: 'Change' }));
    act(() => {
      window.dispatchEvent(
        new MessageEvent('message', {
          data: pick,
          source: screen.getByTitle<HTMLIFrameElement>('artifact frame').contentWindow,
        }),
      );
    });
    act(() => {
      window.dispatchEvent(
        new MessageEvent('message', {
          data: { source: 'aura-annotate', type: 'at', n: 1, rect: pick.rect },
          source: screen.getByTitle<HTMLIFrameElement>('artifact frame').contentWindow,
        }),
      );
    });
    fireEvent.change(await screen.findByRole('textbox', { name: /Ordini/ }), {
      target: { value: 'blu' },
    });
    fireEvent.click(change());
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

  it.each(routes)('goes through at once from %s', async (_name, inDrawer, close) => {
    const onClose = vi.fn();
    render(mount(inDrawer, onClose));
    await pin();
    close();
    expect(onClose).toHaveBeenCalledOnce();
  });

  it.each([
    ['the desktop panel', false],
    ['the drawer', true],
  ])('Escape right after Change in %s ends the changes, not the panel', async (_n, inDrawer) => {
    const onClose = vi.fn();
    render(mount(inDrawer, onClose));
    fireEvent.click(await screen.findByRole('button', { name: 'Change' }));
    fireEvent.keyDown(change(), { key: 'Escape' });
    expect(onClose).not.toHaveBeenCalled();
    expect(change().getAttribute('aria-pressed')).toBe('false');
    fireEvent.keyDown(change(), { key: 'Escape' });
    expect(onClose).toHaveBeenCalledOnce();
  });

  it.each([
    ['the desktop panel', false],
    ['the drawer', true],
  ])('Escape in %s ends the changes first, then closes', async (_n, inDrawer) => {
    const onClose = vi.fn();
    render(mount(inDrawer, onClose));
    await pin();
    fireEvent.click(change());
    fireEvent.keyDown(change(), { key: 'Escape' });
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.keyDown(change(), { key: 'Escape' });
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
  it('lets go of the pins it sends on a phone, where sending closes the panel', async () => {
    window.matchMedia = (query: string) => mediaQueryList(query, false);
    const sent = vi.fn(() => true);
    registerChatSender(sent);
    function Phone() {
      const surfaces = useSurfaceRestore();
      const side = useSidePanel(surfaces, [], 'conv-1', vi.fn());
      return (
        <SidePanelContext.Provider value={side.slot}>
          <button
            type="button"
            onClick={() => {
              side.open(artifactFrom('chat'));
            }}
          >
            open
          </button>
          <SidePanelDrawer
            open={side.active}
            tenant={side.tenant}
            conversationId="conv-1"
            onClose={side.close}
            onOpenBoard={vi.fn()}
            onShowList={vi.fn()}
          />
        </SidePanelContext.Provider>
      );
    }
    render(
      <QueryClientProvider client={seededClient()}>
        <Phone />
      </QueryClientProvider>,
    );
    fireEvent.click(screen.getByRole('button', { name: 'open' }));
    await pin();
    fireEvent.click(screen.getByRole('button', { name: 'Send the change' }));
    expect(sent).toHaveBeenCalledOnce();
    expect(screen.queryByTestId('viewer-html-1')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'open' }));
    await screen.findByTestId('viewer-html-1');
    expect(screen.queryByRole('button', { name: /Ordini/ })).toBeNull();
  });

  it.each([
    ['another tenant', { kind: 'list' } as const],
    ['a conversation change', null],
  ])('keeps the pins when %s replaces the artifact', async (_name, next) => {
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
    expect(screen.queryByRole('button', { name: /Ordini/ })).toBeNull();

    rerender(drawerWith(artifactFrom('chat')));
    expect(await screen.findByRole('button', { name: /Ordini/ })).toBeTruthy();
  });
});
