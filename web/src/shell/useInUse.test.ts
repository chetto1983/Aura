import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { renderHook } from '@testing-library/react';
import { useInUse } from './useInUse';

const MINUTE = 60_000;
const server = vi.fn<typeof fetch>();
let visible: DocumentVisibilityState;
let focused: boolean;

function answer(status: number) {
  server.mockImplementation(() =>
    Promise.resolve(new Response(status === 204 ? null : '{}', { status })),
  );
}

function touch(type = 'pointerdown', target: EventTarget = document.body) {
  target.dispatchEvent(new Event(type, { bubbles: true }));
}

const wait = (ms: number) => vi.advanceTimersByTimeAsync(ms);

describe('useInUse', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal('fetch', server);
    server.mockReset();
    answer(204);
    visible = 'visible';
    focused = true;
    vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visible);
    vi.spyOn(document, 'hasFocus').mockImplementation(() => focused);
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('pings at the first touch and not before', async () => {
    renderHook(() => {
      useInUse();
    });
    await wait(10 * MINUTE);
    expect(server).not.toHaveBeenCalled();
    touch();
    expect(server).toHaveBeenCalledOnce();
    expect(server.mock.calls[0]?.[0]).toBe('/api/push/in-use');
    expect(server.mock.calls[0]?.[1]).toMatchObject({ method: 'POST' });
    expect(server.mock.calls[0]?.[1]?.body).toBeUndefined();
  });

  it.each(['pointerdown', 'keydown', 'wheel'])('counts a %s that its surface keeps', (type) => {
    const surface = document.body.appendChild(document.createElement('div'));
    surface.addEventListener(type, (event) => {
      event.stopPropagation();
    });
    renderHook(() => {
      useInUse();
    });
    touch(type, surface);
    surface.remove();
    expect(server).toHaveBeenCalledOnce();
  });

  it('pings once a minute while it is touched', async () => {
    renderHook(() => {
      useInUse();
    });
    for (let second = 0; second < 180; second += 1) {
      touch(second % 2 === 0 ? 'keydown' : 'pointerdown');
      await wait(1000);
    }
    // At 0, 60, 120 and 180 seconds.
    expect(server).toHaveBeenCalledTimes(4);
  });

  it('says a last touch at the end of its minute, then nothing', async () => {
    renderHook(() => {
      useInUse();
    });
    touch();
    await wait(50_000);
    touch();
    await wait(9_999);
    expect(server).toHaveBeenCalledOnce();
    await wait(1);
    expect(server).toHaveBeenCalledTimes(2);
    await wait(60 * MINUTE);
    expect(server).toHaveBeenCalledTimes(2);
    touch();
    expect(server).toHaveBeenCalledTimes(3);
  });

  it('says nothing for a page that is hidden or has not the focus', async () => {
    renderHook(() => {
      useInUse();
    });
    visible = 'hidden';
    touch();
    visible = 'visible';
    focused = false;
    touch();
    expect(server).not.toHaveBeenCalled();
    focused = true;
    touch();
    expect(server).toHaveBeenCalledOnce();
    // Touched, then left before the minute ends.
    await wait(1000);
    touch();
    focused = false;
    await wait(10 * MINUTE);
    expect(server).toHaveBeenCalledOnce();
  });

  it.each([
    [2 * MINUTE - 1, 2],
    [2 * MINUTE, 1],
  ])('counts a touch of %i ms ago when the timer comes late', async (age, pings) => {
    renderHook(() => {
      useInUse();
    });
    touch();
    await wait(1000);
    touch();
    // The computer slept: the clock went on, the timer did not.
    vi.setSystemTime(Date.now() + age - 59_000);
    await wait(59_000);
    expect(server).toHaveBeenCalledTimes(pings);
  });

  it('stops where the server sends no notices', async () => {
    answer(503);
    renderHook(() => {
      useInUse();
    });
    touch();
    touch();
    await wait(MINUTE);
    touch();
    await wait(MINUTE);
    expect(server).toHaveBeenCalledOnce();
  });

  it('tries again after any other failure', async () => {
    server.mockRejectedValueOnce(new TypeError('no network'));
    renderHook(() => {
      useInUse();
    });
    touch();
    await wait(MINUTE);
    answer(500);
    touch();
    await wait(MINUTE);
    answer(204);
    touch();
    expect(server).toHaveBeenCalledTimes(3);
  });

  it('stops with the cockpit', async () => {
    const { unmount } = renderHook(() => {
      useInUse();
    });
    touch();
    await wait(1000);
    touch();
    unmount();
    touch();
    await wait(MINUTE);
    expect(server).toHaveBeenCalledOnce();
  });
});
