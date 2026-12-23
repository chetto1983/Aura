import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import { StrictMode } from 'react';
import { useCloseRequest } from '../useCloseRequest';
import { closeRequest, liveWatchers, stubCloseWatcher } from './closeWatcherStub';

beforeEach(() => {
  stubCloseWatcher();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function mount(open: boolean, onClose: () => void, strict = false) {
  return renderHook(
    (props: { open: boolean; onClose: () => void }) => {
      useCloseRequest(props.open, props.onClose);
    },
    { initialProps: { open, onClose }, ...(strict ? { wrapper: StrictMode } : {}) },
  );
}

function back() {
  act(() => {
    closeRequest();
  });
}

describe('useCloseRequest', () => {
  it('watches only while open, and a close request reaches the latest onClose once', () => {
    const first = vi.fn();
    const latest = vi.fn();
    const hook = mount(false, first);
    expect(liveWatchers()).toHaveLength(0);
    hook.rerender({ open: true, onClose: first });
    hook.rerender({ open: true, onClose: latest });
    expect(liveWatchers()).toHaveLength(1);
    back();
    expect(latest).toHaveBeenCalledTimes(1);
    expect(first).not.toHaveBeenCalled();
  });

  it.each(['closing another way', 'unmounting'])(
    '%s destroys the watcher without calling onClose',
    (how) => {
      const onClose = vi.fn();
      const hook = mount(true, onClose);
      if (how === 'unmounting') hook.unmount();
      else hook.rerender({ open: false, onClose });
      expect(liveWatchers()).toHaveLength(0);
      expect(onClose).not.toHaveBeenCalled();
    },
  );

  it('keeps one live watcher through StrictMode and a quick open, close, open', () => {
    const onClose = vi.fn();
    const hook = mount(true, onClose, true);
    expect(liveWatchers()).toHaveLength(1);
    hook.rerender({ open: false, onClose });
    hook.rerender({ open: true, onClose });
    expect(liveWatchers()).toHaveLength(1);
  });

  // A request spends the watcher: a layer that declines must still get the next Back.
  it('arms again when the layer stays open after a close request', () => {
    const onClose = vi.fn();
    mount(true, onClose);
    back();
    back();
    expect(onClose).toHaveBeenCalledTimes(2);
    expect(liveWatchers()).toHaveLength(1);
  });

  it('sends a close request to the last layer opened and leaves the first', () => {
    const below = vi.fn();
    const above = vi.fn();
    mount(true, below);
    const top = mount(true, above);
    back();
    top.rerender({ open: false, onClose: above });
    expect(above).toHaveBeenCalledTimes(1);
    expect(below).not.toHaveBeenCalled();
    expect(liveWatchers()).toHaveLength(1);
  });

  it('does nothing, and writes no history entry, without CloseWatcher', () => {
    vi.unstubAllGlobals();
    expect('CloseWatcher' in window).toBe(false);
    const push = vi.spyOn(window.history, 'pushState');
    const replace = vi.spyOn(window.history, 'replaceState');
    const onClose = vi.fn();
    mount(true, onClose).unmount();
    expect(push).not.toHaveBeenCalled();
    expect(replace).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
    push.mockRestore();
    replace.mockRestore();
  });
});

// Chrome 159, measured: with the focus in a frame, Back reaches no watcher and the page changes.
describe('useCloseRequest — Back with the focus in a frame', () => {
  let navigation: EventTarget;
  let frame: HTMLIFrameElement;

  beforeEach(() => {
    navigation = Object.assign(new EventTarget(), { currentEntry: { index: 1 } });
    vi.stubGlobal('navigation', navigation);
    frame = document.createElement('iframe');
    document.body.appendChild(frame);
    frame.focus();
  });

  afterEach(() => {
    frame.remove();
  });

  // Back by default: to the entry before the current one.
  function traverse(over: { navigationType?: string; cancelable?: boolean; to?: number } = {}) {
    const event = new Event('navigate', { cancelable: over.cancelable ?? true });
    Object.assign(event, {
      navigationType: over.navigationType ?? 'traverse',
      destination: { index: over.to ?? 0 },
    });
    act(() => {
      navigation.dispatchEvent(event);
    });
    return event;
  }

  it('keeps the page and closes the top layer only, once', () => {
    expect(document.activeElement).toBe(frame);
    const below = vi.fn();
    const above = vi.fn();
    mount(true, below);
    mount(true, above);
    expect(traverse().defaultPrevented).toBe(true);
    expect(above).toHaveBeenCalledTimes(1);
    expect(below).not.toHaveBeenCalled();
  });

  it('asks again on the next Back when the layer stays open', () => {
    const onClose = vi.fn();
    mount(true, onClose);
    traverse();
    traverse();
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  // A watcher is armed again after a close request; that must not reorder the layers.
  it('keeps the layers in the order they opened after a declined close request', () => {
    const below = vi.fn();
    const above = vi.fn();
    mount(true, below);
    mount(true, above);
    back();
    traverse();
    expect(above).toHaveBeenCalledTimes(2);
    expect(below).not.toHaveBeenCalled();
  });

  it('returns to the layer below once the top one has closed', () => {
    const below = vi.fn();
    const above = vi.fn();
    mount(true, below);
    mount(true, above).rerender({ open: false, onClose: above });
    traverse();
    expect(below).toHaveBeenCalledTimes(1);
    expect(above).not.toHaveBeenCalled();
  });

  it.each([
    ['the focus is not in a frame', {}, false],
    ['the traverse cannot be cancelled', { cancelable: false }, true],
    ['the navigation is a push', { navigationType: 'push' }, true],
    ['the navigation is a replace', { navigationType: 'replace' }, true],
    ['the traverse goes forward', { to: 2 }, true],
  ])('leaves it alone when %s', (_why, over, framed) => {
    const onClose = vi.fn();
    mount(true, onClose);
    const outside = document.body.appendChild(document.createElement('button'));
    if (!framed) outside.focus();
    expect(traverse(over).defaultPrevented).toBe(false);
    expect(onClose).not.toHaveBeenCalled();
    outside.remove();
  });

  it('listens only while a layer is open', () => {
    const add = vi.spyOn(navigation, 'addEventListener');
    const remove = vi.spyOn(navigation, 'removeEventListener');
    const onClose = vi.fn();
    const first = mount(true, onClose);
    const second = mount(true, onClose);
    expect(add).toHaveBeenCalledTimes(1);
    first.unmount();
    expect(remove).not.toHaveBeenCalled();
    second.rerender({ open: false, onClose });
    expect(remove).toHaveBeenCalledTimes(1);
    expect(traverse().defaultPrevented).toBe(false);
  });

  // Where Back cannot reach a watcher at all, it stays the browser's.
  it('does nothing without CloseWatcher', () => {
    vi.unstubAllGlobals();
    vi.stubGlobal('navigation', navigation);
    const onClose = vi.fn();
    mount(true, onClose);
    expect(traverse().defaultPrevented).toBe(false);
    expect(onClose).not.toHaveBeenCalled();
  });
});
