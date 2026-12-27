import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { renderHook } from '@testing-library/react';
import { useInUse } from './useInUse';

const MINUTE = 60_000;
const server = vi.fn<typeof fetch>();
let visible: DocumentVisibilityState;
let focused: boolean;

function answer(status: number, error = '') {
  server.mockImplementation(() =>
    Promise.resolve(new Response(status === 204 ? null : JSON.stringify({ error }), { status })),
  );
}

/** What the server was asked, in order: POST is a ping, DELETE the page that goes. */
const asked = () => server.mock.calls.map(([, init]) => init?.method);

function show(state: DocumentVisibilityState) {
  visible = state;
  document.dispatchEvent(new Event('visibilitychange'));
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
    answer(503, 'push_unavailable');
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

  it('tries again after any other failure, a database away for a moment included', async () => {
    server.mockRejectedValueOnce(new TypeError('no network'));
    renderHook(() => {
      useInUse();
    });
    touch();
    await wait(MINUTE);
    answer(500, 'push_failed');
    touch();
    await wait(MINUTE);
    answer(503, 'operation registry unavailable');
    touch();
    await wait(MINUTE);
    answer(204);
    touch();
    expect(asked()).toEqual(['POST', 'POST', 'POST', 'POST']);
  });

  it.each([
    [
      'is hidden',
      () => {
        show('hidden');
      },
    ],
    [
      'closes',
      () => {
        window.dispatchEvent(new Event('pagehide'));
      },
    ],
  ])('says at once that the page %s, and pings again at a touch', async (_, leave) => {
    renderHook(() => {
      useInUse();
    });
    touch();
    await wait(5000);
    // One more touch is due at the end of the minute, and goes with the page.
    touch();
    leave();
    expect(asked()).toEqual(['POST', 'DELETE']);
    expect(server.mock.calls[1]?.[0]).toBe('/api/push/in-use');
    // It outlives the page, and carries what the write boundary asks of a write.
    expect(server.mock.calls[1]?.[1]).toMatchObject({
      keepalive: true,
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
    });
    await wait(10 * MINUTE);
    expect(asked()).toEqual(['POST', 'DELETE']);
    show('visible');
    expect(asked()).toEqual(['POST', 'DELETE']);
    touch();
    expect(asked()).toEqual(['POST', 'DELETE', 'POST']);
  });

  it('says it once when a page is hidden and then closes', async () => {
    renderHook(() => {
      useInUse();
    });
    touch();
    await wait(1000);
    show('hidden');
    window.dispatchEvent(new Event('pagehide'));
    expect(asked()).toEqual(['POST', 'DELETE']);
  });

  it('says nothing when there is no ping to end', async () => {
    renderHook(() => {
      useInUse();
    });
    show('hidden');
    show('visible');
    touch();
    await wait(2 * MINUTE);
    show('hidden');
    expect(asked()).toEqual(['POST']);
  });

  it('says it again after a ping that was still on its way', async () => {
    let arrive: (response: Response) => void = () => undefined;
    server.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          arrive = resolve;
        }),
    );
    renderHook(() => {
      useInUse();
    });
    touch();
    show('hidden');
    expect(asked()).toEqual(['POST', 'DELETE']);
    arrive(new Response(null, { status: 204 }));
    await wait(1);
    expect(asked()).toEqual(['POST', 'DELETE', 'DELETE']);
  });

  it('is not troubled by a goodbye that fails', async () => {
    renderHook(() => {
      useInUse();
    });
    touch();
    await wait(1000);
    server.mockRejectedValueOnce(new TypeError('no network'));
    show('hidden');
    await wait(1000);
    show('visible');
    touch();
    expect(asked()).toEqual(['POST', 'DELETE', 'POST']);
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
