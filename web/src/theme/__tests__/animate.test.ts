import { act, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ANIMATE_STORAGE_KEY, getAnimate, setAnimate, useAnimateAura } from '../animate';

describe('animate', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    setAnimate(true); // resets the module's own state, which survives a test
    localStorage.clear();
  });

  it('defaults to on', () => {
    expect(getAnimate()).toBe(true);
  });

  it('persists off', () => {
    setAnimate(false);
    expect(localStorage.getItem(ANIMATE_STORAGE_KEY)).toBe('off');
    expect(getAnimate()).toBe(false);
    setAnimate(true);
    expect(localStorage.getItem(ANIMATE_STORAGE_KEY)).toBe('on');
  });

  it('reads on from an unknown stored value', () => {
    localStorage.setItem(ANIMATE_STORAGE_KEY, 'maybe');
    expect(getAnimate()).toBe(true);
  });

  it('survives a storage that throws on read', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied');
    });
    expect(getAnimate()).toBe(true);
  });

  it('follows the choice in this tab when storage throws on write and read', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('denied');
    });
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied');
    });
    expect(() => {
      setAnimate(false);
    }).not.toThrow();
    expect(getAnimate()).toBe(false);
  });

  it('updates the same tab without a reload, and another tab through the storage event', () => {
    const { result } = renderHook(() => useAnimateAura());
    expect(result.current).toBe(true);
    act(() => {
      setAnimate(false);
    });
    expect(result.current).toBe(false);
    act(() => {
      localStorage.setItem(ANIMATE_STORAGE_KEY, 'on');
      window.dispatchEvent(new StorageEvent('storage', { key: ANIMATE_STORAGE_KEY }));
    });
    expect(result.current).toBe(true);
  });

  it('stops listening once unmounted', () => {
    const { unmount } = renderHook(() => useAnimateAura());
    unmount();
    expect(() => {
      setAnimate(false);
    }).not.toThrow();
  });

  it('notifies listeners only when the value changes', () => {
    const listener = vi.fn();
    const { result } = renderHook(() => {
      listener();
      return useAnimateAura();
    });
    expect(result.current).toBe(true);
    listener.mockClear();
    act(() => {
      setAnimate(true);
    });
    expect(listener).not.toHaveBeenCalled();
    act(() => {
      setAnimate(false);
    });
    expect(listener).toHaveBeenCalled();
    listener.mockClear();
    act(() => {
      setAnimate(false);
    });
    expect(listener).not.toHaveBeenCalled();
  });
});
