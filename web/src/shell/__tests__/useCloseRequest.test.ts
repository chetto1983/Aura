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
