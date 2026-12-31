import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { registerChatSender } from '../chat/composer/chatSender';
import { mediaQueryList } from '../test/mediaQuery';
import { SIDE_PANEL_IDS, useSidePanel } from './useSidePanel';
import { useSurfaceRestore } from './useSurfaceRestore';

const BASE_PANEL_IDS = ['chat-navigation', 'chat-workspace'] as const;
const STORAGE_KEY = 'aura.shell.side-panel';
const BROWSER = { kind: 'browser', session: 'default' } as const;
const ARTIFACT = {
  kind: 'artifact',
  assetId: 'html-1',
  fileName: 'kpi.html',
  mimeType: 'text/html',
  from: 'chat',
} as const;
let desktop = true;

beforeEach(() => {
  localStorage.clear();
  desktop = true;
  registerChatSender(send);
  window.matchMedia = (query: string) => mediaQueryList(query, desktop);
});

afterEach(() => {
  localStorage.clear();
});

function readStored(): unknown {
  const raw = localStorage.getItem(STORAGE_KEY);
  return raw === null ? null : JSON.parse(raw);
}

const showChat = vi.fn();
const send = vi.fn<(text: string) => boolean>(() => true);

function useSlot(conversationId = 'thread-1') {
  const surfaces = useSurfaceRestore();
  return { surfaces, side: useSidePanel(surfaces, BASE_PANEL_IDS, conversationId, showChat) };
}

describe('useSidePanel', () => {
  it('sends to the chat and keeps the panel on a desktop', () => {
    send.mockClear();
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.open(ARTIFACT);
    });
    act(() => {
      result.current.side.slot.sendToChat('pins', () => undefined);
    });
    expect(send).toHaveBeenCalledExactlyOnceWith('pins');
    expect(result.current.side.tenant?.kind).toBe('artifact');
  });

  it('sends to the chat and closes the drawer on a phone', async () => {
    send.mockClear();
    desktop = false;
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.open(ARTIFACT);
    });
    await waitFor(() => {
      expect(result.current.side.active).toBe(true);
    });
    act(() => {
      result.current.side.slot.sendToChat('pins', () => undefined);
    });
    expect(send).toHaveBeenCalledExactlyOnceWith('pins');
    await waitFor(() => {
      expect(result.current.side.active).toBe(false);
    });
  });

  it.each([true, false])(
    'stays, and shows the chat, when it takes nothing (desktop %s)',
    (wide) => {
      desktop = wide;
      send.mockReturnValueOnce(false);
      showChat.mockClear();
      const { result } = renderHook(() => useSlot());
      act(() => {
        result.current.side.open(ARTIFACT);
      });
      let sent = true;
      act(() => {
        sent = result.current.side.slot.sendToChat('pins', () => undefined);
      });
      expect(sent).toBe(false);
      expect(showChat).toHaveBeenCalledOnce();
      expect(result.current.side.tenant?.kind).toBe('artifact');
    },
  );

  it('sends on a phone without bringing back the nav drawer the panel replaced', () => {
    desktop = false;
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.surfaces.openNav();
    });
    act(() => {
      result.current.side.open(ARTIFACT);
    });
    expect(result.current.surfaces.navWasOpenBeforeOverlay).toBe(true);
    act(() => {
      result.current.side.slot.sendToChat('pins', () => undefined);
    });
    expect(result.current.surfaces.overlayOpen).toBe(false);
    expect(result.current.surfaces.navOpen).toBe(false);
  });

  it('holds one tenant: opening the browser replaces the list, and the list replaces it', () => {
    const { result } = renderHook(() => useSlot());

    act(() => {
      result.current.side.open({ kind: 'list' });
    });
    expect(result.current.side.tenant?.kind).toBe('list');
    expect(result.current.side.panelIds).toEqual([...BASE_PANEL_IDS, SIDE_PANEL_IDS.list]);

    act(() => {
      result.current.side.open(BROWSER);
    });
    expect(result.current.side.tenant).toMatchObject(BROWSER);
    expect(result.current.side.panelIds).toEqual([...BASE_PANEL_IDS, SIDE_PANEL_IDS.browser]);

    act(() => {
      result.current.side.open({ kind: 'list' });
    });
    expect(result.current.side.panelIds).toEqual([...BASE_PANEL_IDS, SIDE_PANEL_IDS.list]);
  });

  it('autoOpen takes an empty slot, the list or a browser', () => {
    const { result } = renderHook(() => useSlot());

    act(() => {
      result.current.side.autoOpen(BROWSER);
    });
    expect(result.current.side.tenant).toMatchObject(BROWSER);

    act(() => {
      result.current.side.open({ kind: 'list' });
    });
    act(() => {
      result.current.side.autoOpen(BROWSER);
    });
    expect(result.current.side.tenant).toMatchObject(BROWSER);

    act(() => {
      result.current.side.autoOpen({ kind: 'list' });
    });
    expect(result.current.side.tenant).toMatchObject(BROWSER);
  });

  it('re-keys a held browser: every open bumps its epoch, an auto-open only under a new once-key', () => {
    const { result } = renderHook(() => useSlot());
    const epoch = () =>
      result.current.side.tenant?.kind === 'browser' ? result.current.side.tenant.epoch : -1;

    act(() => {
      result.current.side.autoOpen(BROWSER, 'c1:1:default');
    });
    const first = epoch();
    expect(first).toBeGreaterThan(0);
    act(() => {
      result.current.side.autoOpen(BROWSER, 'c1:1:default');
    });
    expect(epoch()).toBe(first);
    act(() => {
      result.current.side.autoOpen(BROWSER, 'c1:5:default');
    });
    const second = epoch();
    expect(second).toBeGreaterThan(first);
    act(() => {
      result.current.side.open(BROWSER);
    });
    expect(epoch()).toBeGreaterThan(second);
    act(() => {
      result.current.side.autoOpen({ kind: 'browser', session: 'bank' }, 'c1:9:bank');
    });
    expect(result.current.side.tenant).toMatchObject({ kind: 'browser', session: 'bank' });
  });

  it('no turn of Aura takes a page out of the person’s hands, then or when they close it', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.slot.autoOpenBrowser('default', 'c1:1:default');
    });
    const mine = result.current.side.tenant;
    act(() => {
      result.current.side.slot.browserDriven('default', true);
    });
    const nextTurn = () => {
      act(() => {
        result.current.side.slot.autoOpenBrowser('default', 'c1:5:default');
        result.current.side.slot.autoOpenBrowser('bank', 'c1:5:bank');
      });
    };
    nextTurn();
    expect(result.current.side.tenant).toBe(mine);
    act(() => {
      result.current.side.close();
      result.current.side.slot.browserLeft('default');
    });
    nextTurn();
    expect(result.current.side.tenant?.kind).toBe('activity');
    act(() => {
      result.current.side.slot.autoOpenBrowser('default', 'c1:9:default');
    });
    expect(result.current.side.tenant).toMatchObject(BROWSER);
  });

  it('a page handed back on a phone brings the chat back, and closes nothing else', async () => {
    desktop = false;
    const { result } = renderHook(() => useSlot());
    const openBrowser = async (session: string) => {
      act(() => {
        result.current.side.open({ kind: 'browser', session });
      });
      await waitFor(() => {
        expect(result.current.side.slot.shownSession).toBe(session);
      });
    };
    await openBrowser('default');
    act(() => {
      result.current.side.slot.handBack('default');
    });
    expect(result.current.side.active).toBe(false);
    expect(result.current.surfaces.navOpen).toBe(false);
    expect(result.current.side.slot.handedBack).toMatchObject({ session: 'default', seq: 1 });

    // The answer may come after X, with something else open there by then.
    act(() => {
      result.current.side.open({ kind: 'list' });
    });
    await waitFor(() => {
      expect(result.current.side.active).toBe(true);
    });
    act(() => {
      result.current.side.slot.handBack('default');
    });
    expect(result.current.side.listShown).toBe(true);
    await openBrowser('bank');
    act(() => {
      result.current.side.slot.handBack('default');
    });
    expect(result.current.side.slot.shownSession).toBe('bank');
  });

  it('a page handed back on a desktop stays in sight', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.open(BROWSER);
    });
    const shown = result.current.side.tenant;
    act(() => {
      result.current.side.slot.handBack('default');
    });
    expect(result.current.side.tenant).toBe(shown);
  });

  it('a browser out of sight on a phone does not read as shown, and only the person brings it back', async () => {
    desktop = false;
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.open(BROWSER);
    });
    await waitFor(() => {
      expect(result.current.side.slot.shownSession).toBe('default');
    });
    act(() => {
      result.current.surfaces.closeOverlay('explicit');
    });
    expect(result.current.side.tenant?.kind).toBe('browser');
    expect(result.current.side.slot.shownSession).toBeNull();
    act(() => {
      result.current.side.autoOpen(BROWSER, 'c1:7:default');
    });
    expect(result.current.side.slot.shownSession).toBeNull();
    act(() => {
      result.current.side.slot.openBrowser('default');
    });
    await waitFor(() => {
      expect(result.current.side.slot.shownSession).toBe('default');
    });
  });

  it('a list auto-open takes the slot from a browser held out of sight on a phone', async () => {
    desktop = false;
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.open(BROWSER);
    });
    await waitFor(() => {
      expect(result.current.side.active).toBe(true);
    });
    act(() => {
      result.current.surfaces.closeOverlay('explicit');
    });
    expect(result.current.side.tenant?.kind).toBe('browser');
    act(() => {
      result.current.side.autoOpen({ kind: 'list' });
    });
    await waitFor(() => {
      expect(result.current.side.tenant).toEqual({ kind: 'list' });
    });
    expect(result.current.side.active).toBe(true);
  });

  it('a list auto-open leaves a browser the operator is watching', async () => {
    desktop = false;
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.open(BROWSER);
    });
    await waitFor(() => {
      expect(result.current.side.active).toBe(true);
    });
    act(() => {
      result.current.side.autoOpen({ kind: 'list' });
    });
    expect(result.current.side.tenant?.kind).toBe('browser');
  });

  it('keeps its callbacks stable across renders', () => {
    const { result, rerender } = renderHook(() => useSlot());
    const before = result.current.side;
    rerender();
    const { open, close, autoOpen, toggleList } = result.current.side;
    expect([open, close, autoOpen, toggleList]).toEqual([
      before.open,
      before.close,
      before.autoOpen,
      before.toggleList,
    ]);
    expect(open).toBe(before.open);
    expect(close).toBe(before.close);
  });

  it('opens an artifact in the slot and replaces the browser', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.open(BROWSER);
    });
    act(() => {
      result.current.side.slot.openArtifact(
        { assetId: 'html-1', fileName: 'kpi.html', mimeType: 'text/html' },
        'chat',
      );
    });
    expect(result.current.side.tenant).toEqual(ARTIFACT);
    expect(result.current.side.panelIds).toEqual([...BASE_PANEL_IDS, 'chat-artifact']);
    act(() => {
      result.current.side.open(BROWSER);
    });
    expect(result.current.side.tenant).toMatchObject(BROWSER);
  });

  it('a delivery does not replace an open artifact with the list', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.open(ARTIFACT);
    });
    act(() => {
      result.current.side.autoOpen({ kind: 'list' });
    });
    expect(result.current.side.tenant).toEqual(ARTIFACT);
  });

  it('a browser auto-open leaves an artifact the operator opened', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.open(ARTIFACT);
    });
    act(() => {
      result.current.side.autoOpen({ kind: 'browser', session: 'x' }, 'c1:2:x');
    });
    expect(result.current.side.tenant).toEqual(ARTIFACT);
  });

  it('never auto-opens an artifact', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.autoOpen(ARTIFACT);
    });
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
  });

  it('closes the artifact tenant when the conversation changes', () => {
    const { result, rerender } = renderHook(({ id }) => useSlot(id), {
      initialProps: { id: 'thread-1' },
    });
    act(() => {
      result.current.side.open(ARTIFACT);
    });
    expect(result.current.side.tenant?.kind).toBe('artifact');
    rerender({ id: 'thread-2' });
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
  });

  it('does not persist the artifact tenant', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.open(ARTIFACT);
    });
    expect(result.current.side.tenant?.kind).toBe('artifact');
    expect(localStorage.getItem(STORAGE_KEY)).toBeNull();
  });

  it('never opens the browser by itself on a phone, where it would cover the chat', () => {
    desktop = false;
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.autoOpen(BROWSER, 'c1:4:default');
    });
    expect(result.current.side.tenant).toBeNull();
    expect(result.current.side.active).toBe(false);
    act(() => {
      result.current.side.slot.openBrowser('default');
    });
    expect(result.current.side.tenant).toMatchObject(BROWSER);
    expect(result.current.side.active).toBe(true);
  });

  it('auto-opens once per once-key', () => {
    const { result } = renderHook(() => useSlot());

    act(() => {
      result.current.side.autoOpen(BROWSER, 'c1:4:default');
    });
    expect(result.current.side.tenant).toMatchObject(BROWSER);
    act(() => {
      result.current.side.close();
    });
    act(() => {
      result.current.side.autoOpen(BROWSER, 'c1:4:default');
    });
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });

    act(() => {
      result.current.side.autoOpen(BROWSER, 'c1:9:default');
    });
    expect(result.current.side.tenant).toMatchObject(BROWSER);
  });

  it('never persists the browser tenant', async () => {
    const { result } = renderHook(() => useSlot());

    act(() => {
      result.current.side.open({ kind: 'list' });
    });
    await waitFor(() => {
      expect(readStored()).toEqual({ kind: 'list' });
    });
    act(() => {
      result.current.side.open(BROWSER);
    });
    await waitFor(() => {
      expect(readStored()).toBeNull();
    });
  });

  it('closes the browser tenant when the conversation changes', () => {
    const { result, rerender } = renderHook(({ conversationId }) => useSlot(conversationId), {
      initialProps: { conversationId: 'thread-a' },
    });
    act(() => {
      result.current.side.open(BROWSER);
    });
    expect(result.current.side.tenant).toMatchObject(BROWSER);

    rerender({ conversationId: 'thread-b' });

    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
    expect(result.current.side.panelMounted).toBe(true);
  });

  it('closes the mobile drawer when the conversation changes under a browser tenant', async () => {
    desktop = false;
    const { result, rerender } = renderHook(({ conversationId }) => useSlot(conversationId), {
      initialProps: { conversationId: 'thread-a' },
    });
    act(() => {
      result.current.side.open(BROWSER);
    });
    expect(result.current.side.active).toBe(true);

    rerender({ conversationId: 'thread-b' });

    await waitFor(() => {
      expect(result.current.surfaces.overlayOpen).toBe(false);
    });
    expect(result.current.side.active).toBe(false);
  });

  it('removes the retired keys', () => {
    localStorage.setItem('aura.shell.artifacts-open', '1');
    localStorage.setItem(
      'aura.shell.worker-pane',
      JSON.stringify({ conversationId: 'thread-1', childId: 'c', open: true }),
    );

    renderHook(() => useSlot());

    expect(localStorage.getItem('aura.shell.artifacts-open')).toBeNull();
    expect(localStorage.getItem('aura.shell.worker-pane')).toBeNull();
  });

  it('persists the list across remount', () => {
    const first = renderHook(() => useSlot());
    act(() => {
      first.result.current.side.toggleList();
    });
    expect(first.result.current.side.tenant).toEqual({ kind: 'list' });
    first.unmount();

    const second = renderHook(() => useSlot());
    expect(second.result.current.side.tenant).toEqual({ kind: 'list' });
  });

  it('falls back to the base from a worker pane saved before it went', async () => {
    localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({ kind: 'worker', conversationId: 'thread-1', childId: 'child-1' }),
    );
    const { result } = renderHook(() => useSlot());
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
    await waitFor(() => {
      expect(localStorage.getItem(STORAGE_KEY)).toBeNull();
    });
  });

  it('toggles the list on and off', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.toggleList();
    });
    expect(result.current.side.tenant).toEqual({ kind: 'list' });
    act(() => {
      result.current.side.toggleList();
    });
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
  });

  it('toggles the activity on and off, and replaces an open list', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.toggleList();
    });
    act(() => {
      result.current.side.toggleActivity();
    });
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
    expect(result.current.side.panelIds).toEqual([...BASE_PANEL_IDS, SIDE_PANEL_IDS.activity]);
    act(() => {
      result.current.side.toggleActivity();
    });
    expect(result.current.side.tenant).toBeNull();
  });

  it('falls back to the base on corrupted stored JSON', () => {
    for (const raw of [
      '{not json',
      '"list"',
      '{"kind":"worker","conversationId":1}',
      '{"kind":"browser","session":"x"}',
    ]) {
      localStorage.setItem(STORAGE_KEY, raw);
      const { result, unmount } = renderHook(() => useSlot());
      expect(result.current.side.tenant).toEqual({ kind: 'activity' });
      unmount();
    }
  });
});
