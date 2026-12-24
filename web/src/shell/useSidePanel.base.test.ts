import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { mediaQueryList, switchableMatchMedia } from '../test/mediaQuery';
import { useSidePanel } from './useSidePanel';
import { useSurfaceRestore } from './useSurfaceRestore';

const BASE_PANEL_IDS = ['chat-navigation', 'chat-workspace'] as const;
const STORAGE_KEY = 'aura.shell.side-panel';
const BROWSER = { kind: 'browser', session: 'default' } as const;
const artifact = (from: 'chat' | 'list') =>
  ({
    kind: 'artifact',
    assetId: 'html-1',
    fileName: 'kpi.html',
    mimeType: 'text/html',
    from,
  }) as const;
let desktop = true;

beforeEach(() => {
  localStorage.clear();
  desktop = true;
  window.matchMedia = (query: string) => mediaQueryList(query, desktop);
});

afterEach(() => {
  localStorage.clear();
  vi.restoreAllMocks();
});

function useSlot(conversationId = 'thread-1') {
  const surfaces = useSurfaceRestore();
  return { surfaces, side: useSidePanel(surfaces, BASE_PANEL_IDS, conversationId, vi.fn()) };
}

function stored(): unknown {
  const raw = localStorage.getItem(STORAGE_KEY);
  return raw === null ? null : JSON.parse(raw);
}

describe('useSidePanel base tenant', () => {
  it('shows the activity as the base with nothing stored', () => {
    const { result } = renderHook(() => useSlot());
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
    expect(result.current.side.panelMounted).toBe(true);
    expect(result.current.side.activityShown).toBe(true);
    expect(stored()).toBeNull();
  });

  it('closes an artifact opened from the chat back to the base', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.open(artifact('chat'));
    });
    expect(result.current.side.tenant?.kind).toBe('artifact');
    act(() => {
      result.current.side.close();
    });
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
    expect(stored()).toBeNull();
  });

  it('closes a list-opened artifact to the list, and the list to the base', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.open({ kind: 'list' });
    });
    act(() => {
      result.current.side.open(artifact('list'));
    });
    act(() => {
      result.current.side.open({ kind: 'list' });
    });
    expect(result.current.side.tenant).toEqual({ kind: 'list' });
    act(() => {
      result.current.side.close();
    });
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
  });

  it('remembers a collapsed base and reopens it from the toggle', () => {
    const { result, unmount } = renderHook(() => useSlot());
    act(() => {
      result.current.side.close();
    });
    expect(result.current.side.tenant).toBeNull();
    expect(result.current.side.panelMounted).toBe(false);
    expect(stored()).toEqual({ collapsed: true });
    unmount();

    const fresh = renderHook(() => useSlot());
    expect(fresh.result.current.side.tenant).toBeNull();
    act(() => {
      fresh.result.current.side.toggleActivity();
    });
    expect(fresh.result.current.side.tenant).toEqual({ kind: 'activity' });
    expect(stored()).toBeNull();
  });

  it('closes an artifact over a collapsed panel back to collapsed', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.close();
    });
    act(() => {
      result.current.side.open(artifact('chat'));
    });
    expect(result.current.side.tenant?.kind).toBe('artifact');
    act(() => {
      result.current.side.close();
    });
    expect(result.current.side.tenant).toBeNull();
    expect(stored()).toEqual({ collapsed: true });
  });

  it('keeps a held list and the collapsed flag together in storage', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.close();
    });
    act(() => {
      result.current.side.open({ kind: 'list' });
    });
    expect(stored()).toEqual({ kind: 'list', collapsed: true });
    const fresh = renderHook(() => useSlot());
    expect(fresh.result.current.side.tenant).toEqual({ kind: 'list' });
    act(() => {
      fresh.result.current.side.close();
    });
    expect(fresh.result.current.side.tenant).toBeNull();
  });

  it('falls back to the base when a conversation switch drops an artifact', () => {
    const { result, rerender } = renderHook(({ id }) => useSlot(id), {
      initialProps: { id: 'thread-1' },
    });
    act(() => {
      result.current.side.open(artifact('chat'));
    });
    rerender({ id: 'thread-2' });
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
  });

  it('stays collapsed across a conversation switch', () => {
    const { result, rerender } = renderHook(({ id }) => useSlot(id), {
      initialProps: { id: 'thread-1' },
    });
    act(() => {
      result.current.side.close();
    });
    rerender({ id: 'thread-2' });
    expect(result.current.side.tenant).toBeNull();
  });

  it('lets an auto-open replace the base, and closing it returns to the base', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.autoOpen(BROWSER, 'b1');
    });
    expect(result.current.side.tenant).toMatchObject(BROWSER);
    act(() => {
      result.current.side.close();
    });
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
  });

  it('shows an auto-open over a collapsed panel and returns to collapsed', () => {
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.close();
    });
    act(() => {
      result.current.side.autoOpen({ kind: 'list' });
    });
    expect(result.current.side.tenant).toEqual({ kind: 'list' });
    act(() => {
      result.current.side.close();
    });
    expect(result.current.side.tenant).toBeNull();
  });

  it.each([
    ['legacy activity', '{"kind":"activity"}', 'activity'],
    ['legacy list', '{"kind":"list"}', 'list'],
    ['a string', '"x"', 'activity'],
    ['an empty object', '{}', 'activity'],
    ['not JSON', '{oops', 'activity'],
    ['collapsed alone', '{"collapsed":true}', null],
    ['collapsed with a garbage flag', '{"collapsed":"yes"}', 'activity'],
  ])('loads %s without throwing', (_name, raw, kind) => {
    localStorage.setItem(STORAGE_KEY, raw);
    const { result } = renderHook(() => useSlot());
    expect(result.current.side.tenant?.kind ?? null).toBe(kind);
  });

  it('does not throw when storage refuses a write', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('quota', 'QuotaExceededError');
    });
    const { result } = renderHook(() => useSlot());
    expect(() => {
      act(() => {
        result.current.side.close();
      });
    }).not.toThrow();
    expect(result.current.side.tenant).toBeNull();
  });

  it('has no base on a phone: nothing shown and the drawer stays shut', () => {
    desktop = false;
    const { result } = renderHook(() => useSlot());
    expect(result.current.side.tenant).toBeNull();
    expect(result.current.side.panelMounted).toBe(false);
    expect(result.current.surfaces.overlayOpen).toBe(false);
  });

  it('opens the activity in the drawer on a phone, and closing it does not collapse the desktop base', () => {
    desktop = false;
    const { result } = renderHook(() => useSlot());
    act(() => {
      result.current.side.toggleActivity();
    });
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
    expect(result.current.side.active).toBe(true);
    act(() => {
      result.current.side.close();
    });
    expect(result.current.side.tenant).toBeNull();
    expect(stored()).toBeNull();
  });

  it('crosses 64rem: the base goes with the desktop and comes back, a held tenant stays', () => {
    const media = switchableMatchMedia(true);
    window.matchMedia = media.matchMedia;
    const { result } = renderHook(() => useSlot());
    act(() => {
      media.set(false);
    });
    expect(result.current.side.tenant).toBeNull();
    act(() => {
      media.set(true);
    });
    expect(result.current.side.tenant).toEqual({ kind: 'activity' });
    act(() => {
      result.current.side.open({ kind: 'list' });
    });
    act(() => {
      media.set(false);
    });
    expect(result.current.side.tenant).toEqual({ kind: 'list' });
  });
});

describe('useSidePanel closing for a notification', () => {
  beforeEach(() => {
    desktop = false;
  });
  const opened = (request: Parameters<ReturnType<typeof useSlot>['side']['open']>[0]) => {
    const view = renderHook(() => useSlot());
    act(() => {
      view.result.current.side.open(request);
    });
    return view;
  };
  const dismiss = (view: ReturnType<typeof opened>) => {
    act(() => {
      view.result.current.side.closeIfEmpty();
    });
    return view.result.current.side.active;
  };

  it.each([
    { kind: 'activity' },
    { kind: 'list' },
    BROWSER,
    { kind: 'worker', childId: 'w1' },
  ] as const)('closes %o, which holds nothing typed', (request) => {
    expect(dismiss(opened(request))).toBe(false);
  });

  it('keeps an artifact, which may hold unsaved work', () => {
    expect(dismiss(opened(artifact('chat')))).toBe(true);
  });

  it('names what lies under the chat: the conversation, and the panel over it', () => {
    const view = renderHook(({ id }) => useSlot(id), { initialProps: { id: 'thread-1' } });
    const key = () => view.result.current.side.slot.coverKey;
    const bare = key();

    act(() => {
      view.result.current.side.autoOpen({ kind: 'list' });
    });
    const covered = key();
    expect(covered).not.toBe(bare);

    view.rerender({ id: 'thread-2' });
    expect(key()).not.toBe(covered);
  });

  it('keeps the list while a preview is open over it, and closes it once that is gone', () => {
    const view = opened({ kind: 'list' });
    act(() => {
      view.result.current.side.slot.holdPreview?.(true);
    });
    expect(dismiss(view)).toBe(true);
    act(() => {
      view.result.current.side.slot.holdPreview?.(false);
    });
    expect(dismiss(view)).toBe(false);
  });
});
