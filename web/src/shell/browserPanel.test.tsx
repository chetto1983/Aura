import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n/i18n';
import { BrowserTurnCard } from '../chat/browser/BrowserTurnCard';
import type { TurnBrowser } from '../chat/browser/liveBrowserSession';
import { button, DESKTOP, NOTICE, PHONE, stage, words } from '../test/browserLiveView';
import { FakeEventSource } from '../test/fakeEventSource';
import { frame, settlePosts, stubLiveBrowser } from '../test/liveBrowser';
import { SidePanelDrawer, SidePanelResizable } from './ChatSidePanel';
import { SidePanelContext } from './sidePanelContext';
import { useSidePanel } from './useSidePanel';
import { useSurfaceRestore } from './useSurfaceRestore';

// The browser's view, the slot that holds it and the chat's card that opens it, all three real: what
// one does to the page in a person's hands shows only with the others.

const thread = vi.hoisted(() => ({ isRunning: true }));
vi.mock('@assistant-ui/react', () => ({
  useAuiState: (select: (state: { thread: typeof thread }) => unknown) => select({ thread }),
}));
vi.mock('@/components/ui/resizable', () => ({
  ResizableHandle: () => null,
  ResizablePanel: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}));

const nothing = () => undefined;

function turn(turnStart: number, session = 'portal'): TurnBrowser {
  return {
    session,
    view: session,
    turnStart,
    site: 'portal.test',
    step: { verb: 'snapshot', running: false, failed: false },
    callId: `call-${String(turnStart)}`,
  };
}

function Shell({ browser }: { readonly browser: TurnBrowser }) {
  const side = useSidePanel(useSurfaceRestore(), [], 'conv-1', nothing);
  const slot = {
    tenant: side.tenant,
    conversationId: 'conv-1',
    onClose: side.close,
    onOpenBoard: nothing,
    onShowList: nothing,
  };
  const shown = side.tenant?.kind === 'browser' ? side.tenant : null;
  return (
    <SidePanelContext.Provider value={side.slot}>
      <BrowserTurnCard browser={browser} conversationId="conv-1" />
      <p data-testid="handed">{side.slot.handedBack?.seq ?? 0}</p>
      {shown === null ? null : side.isDesktop ? (
        <SidePanelResizable
          {...slot}
          tenant={shown}
          onClose={() => {
            side.close();
          }}
        />
      ) : (
        <SidePanelDrawer {...slot} tenant={shown} open={side.active} />
      )}
    </SidePanelContext.Provider>
  );
}

let live: ReturnType<typeof stubLiveBrowser>;
const streams = () => FakeEventSource.instances.filter((source) => !source.closed);

async function takeControl() {
  frame();
  fireEvent.click(button('Prendi il controllo'));
  await settlePosts();
}

beforeEach(async () => {
  localStorage.clear();
  localStorage.setItem(NOTICE, 'seen');
  await i18n.changeLanguage('it');
});
afterEach(async () => {
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

describe('the page in the person’s hands, on a desktop', () => {
  beforeEach(() => {
    live = stubLiveBrowser(DESKTOP);
  });

  it('stays there when they write in the chat and Aura looks at it', async () => {
    const view = render(<Shell browser={turn(1)} />);
    await takeControl();
    fireEvent.paste(stage(), { clipboardData: { getData: () => 'ca' } });
    view.rerender(<Shell browser={turn(5)} />);
    view.rerender(<Shell browser={turn(7, 'bank')} />);
    fireEvent.paste(stage(), { clipboardData: { getData: () => 'sa' } });
    await settlePosts();
    expect(FakeEventSource.instances).toHaveLength(1);
    expect(button('Riconsegna ad Aura')).toBeTruthy();
    expect(live.sent('view')).not.toContainEqual({ leave: true });
    expect(live.sent('input')).toHaveLength(8);
  });

  it('is not opened again by the same turn once they close it', async () => {
    const view = render(<Shell browser={turn(1)} />);
    await takeControl();
    view.rerender(<Shell browser={turn(5)} />);
    fireEvent.click(button('Chiudi il navigatore'));
    await settlePosts();
    expect(streams()).toHaveLength(0);
    // The next one shows Aura at work, as ever.
    view.rerender(<Shell browser={turn(9)} />);
    expect(streams()).toHaveLength(1);
  });

  it('stays in sight when it is handed back, with the same stream', async () => {
    const view = render(<Shell browser={turn(1)} />);
    await takeControl();
    view.rerender(<Shell browser={turn(5)} />);
    fireEvent.click(button('Riconsegna ad Aura'));
    await settlePosts();
    expect(screen.getByTestId('handed').textContent).toBe('1');
    expect(FakeEventSource.instances).toHaveLength(1);
    expect(button('Prendi il controllo')).toBeTruthy();
  });
});

describe('the page handed back on a phone', () => {
  beforeEach(() => {
    live = stubLiveBrowser(PHONE);
  });

  it('gives the chat back, and the page its own size', async () => {
    render(<Shell browser={turn(1)} />);
    fireEvent.click(button('Apri'));
    await takeControl();
    fireEvent.click(button('Riconsegna'));
    await settlePosts();
    await waitFor(() => {
      expect(streams()).toHaveLength(0);
    });
    expect(screen.getByTestId('handed').textContent).toBe('1');
    expect(live.posts.at(-1)).toEqual({ route: 'view', body: { leave: true } });
  });

  it('stays, and says so, when that did not get there', async () => {
    render(<Shell browser={turn(1)} />);
    fireEvent.click(button('Apri'));
    await takeControl();
    live.reply.mockImplementation(() => new Response(null, { status: 503 }));
    fireEvent.click(button('Riconsegna'));
    await settlePosts();
    expect(words()).toBe('Il comando non è arrivato. Riprova.');
    expect(button('Riconsegna')).toBeTruthy();
    expect(screen.getByTestId('handed').textContent).toBe('0');
  });
});
