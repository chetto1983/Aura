import { cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from 'vitest';
import { AuraLoop } from './AuraLoop';
import { PRESENCE_LOOPS } from './loops';

const videos = () => [...document.querySelectorAll('.aura-loop video')] as HTMLVideoElement[];
function layer(isFront: boolean): HTMLVideoElement {
  const found = videos().find((v) => (v.dataset.front === 'true') === isFront);
  if (found === undefined) throw new Error('layer missing');
  return found;
}
const front = () => layer(true);
const back = () => layer(false);
const fileOf = (url: string | null) => (url ?? '').split('/').pop();
const held = () => videos().map((v) => fileOf(v.getAttribute('src')));

let play: Mock<() => Promise<void>>;
let pause: Mock<() => void>;

describe('AuraLoop', () => {
  beforeEach(() => {
    play = vi.fn<() => Promise<void>>(() => Promise.resolve());
    pause = vi.fn<() => void>();
    vi.spyOn(HTMLMediaElement.prototype, 'play').mockImplementation(play);
    vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(pause);
  });
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it('shows the state poster first', () => {
    render(<AuraLoop state="idle" />);
    expect(front().getAttribute('poster')).toBe(PRESENCE_LOOPS.idle.poster);
  });

  it('loops every state but idle', () => {
    const { rerender } = render(<AuraLoop state="idle" />);
    expect(front().loop).toBe(false);
    rerender(<AuraLoop state="working" />);
    expect(back().loop).toBe(true);
  });

  it('idle rests on its poster after one play', () => {
    render(<AuraLoop state="idle" />);
    expect(play).toHaveBeenCalledTimes(1);
    pause.mockClear();
    fireEvent.ended(front());
    expect(pause).toHaveBeenCalledTimes(1);
    expect(front().currentTime).toBe(0);
    expect(front().getAttribute('poster')).toBe(PRESENCE_LOOPS.idle.poster);
    expect(play).toHaveBeenCalledTimes(1);
  });

  it('crossfades once the next layer plays', () => {
    const { rerender } = render(<AuraLoop state="idle" />);
    const incoming = back();
    rerender(<AuraLoop state="working" />);
    expect(fileOf(incoming.getAttribute('src'))).toBe(fileOf(PRESENCE_LOOPS.working.video));
    expect(front()).not.toBe(incoming);
    fireEvent.playing(incoming);
    expect(front()).toBe(incoming);
    expect(pause).toHaveBeenCalled();
  });

  it('latest state wins a race', () => {
    const { rerender } = render(<AuraLoop state="queued" />);
    const first = front();
    rerender(<AuraLoop state="working" />);
    rerender(<AuraLoop state="success" />);
    fireEvent.playing(back());
    expect(fileOf(front().getAttribute('src'))).toBe(fileOf(PRESENCE_LOOPS.success.video));
    expect(held()).not.toContain(fileOf(PRESENCE_LOOPS.working.video));
    expect(front()).not.toBe(first);
  });

  it('returning to the front state before playing cancels the swap', () => {
    const { rerender } = render(<AuraLoop state="queued" />);
    const original = front();
    rerender(<AuraLoop state="working" />);
    rerender(<AuraLoop state="queued" />);
    expect(front()).toBe(original);
    expect(held()).not.toContain(fileOf(PRESENCE_LOOPS.working.video));
  });

  it('error keeps the poster', () => {
    const { rerender } = render(<AuraLoop state="idle" />);
    const incoming = back();
    rerender(<AuraLoop state="working" />);
    fireEvent.error(incoming);
    expect(front()).toBe(incoming);
    expect(front().getAttribute('poster')).toBe(PRESENCE_LOOPS.working.poster);
  });

  it('a rejected play leaves the poster of the new state, without an unhandled rejection', async () => {
    const unhandled = vi.fn();
    process.on('unhandledRejection', unhandled);
    const { rerender } = render(<AuraLoop state="idle" />);
    play.mockImplementation(() => Promise.reject(new DOMException('blocked', 'NotAllowedError')));
    const incoming = back();
    rerender(<AuraLoop state="working" />);
    await vi.waitFor(() => {
      expect(front()).toBe(incoming);
    });
    expect(front().getAttribute('poster')).toBe(PRESENCE_LOOPS.working.poster);
    await new Promise((resolve) => setTimeout(resolve, 0));
    process.off('unhandledRejection', unhandled);
    expect(unhandled).not.toHaveBeenCalled();
  });

  it('still shows posters and never plays', () => {
    const { rerender } = render(<AuraLoop state="idle" still />);
    rerender(<AuraLoop state="working" still />);
    expect(play).not.toHaveBeenCalled();
    for (const v of videos()) expect(v.hasAttribute('src')).toBe(false);
    expect(front().getAttribute('poster')).toBe(PRESENCE_LOOPS.working.poster);
  });

  it('stops when still turns on', () => {
    const { rerender } = render(<AuraLoop state="working" />);
    pause.mockClear();
    rerender(<AuraLoop state="working" still />);
    expect(pause).toHaveBeenCalled();
    for (const v of videos()) expect(v.hasAttribute('src')).toBe(false);
  });

  it('still turning off again plays the state', () => {
    const { rerender } = render(<AuraLoop state="working" still />);
    expect(play).not.toHaveBeenCalled();
    rerender(<AuraLoop state="working" />);
    expect(play).toHaveBeenCalledTimes(1);
    expect(fileOf(front().getAttribute('src'))).toBe(fileOf(PRESENCE_LOOPS.working.video));
  });

  it('an interrupted play still fronts its layer while it holds the asked state', async () => {
    const { rerender } = render(<AuraLoop state="idle" />);
    play.mockImplementation(() => Promise.reject(new DOMException('interrupted', 'AbortError')));
    const incoming = back();
    rerender(<AuraLoop state="working" />);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(front()).toBe(incoming);
    expect(front().getAttribute('poster')).toBe(PRESENCE_LOOPS.working.poster);
  });

  it('an interrupted play does not front a layer retargeted to a newer state', async () => {
    const { rerender } = render(<AuraLoop state="idle" />);
    const original = front();
    let reject: (reason: unknown) => void = () => undefined;
    play.mockImplementationOnce(
      () =>
        new Promise<void>((_, fail) => {
          reject = fail;
        }),
    );
    rerender(<AuraLoop state="working" />);
    rerender(<AuraLoop state="success" />);
    reject(new DOMException('interrupted', 'AbortError'));
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(front()).toBe(original);
  });

  it('a layer reused after a pause restarts from its first frame', () => {
    const { rerender } = render(<AuraLoop state="idle" />);
    rerender(<AuraLoop state="working" />);
    fireEvent.playing(back());
    const resting = back();
    resting.currentTime = 3;
    rerender(<AuraLoop state="idle" />);
    expect(resting.currentTime).toBe(0);
  });

  it('a settled swap does not request the back layer’s video again', () => {
    const { rerender } = render(<AuraLoop state="idle" />);
    rerender(<AuraLoop state="working" />);
    fireEvent.playing(back());
    const resting = back();
    const before = resting.getAttribute('src');
    const set = vi.spyOn(resting, 'setAttribute');
    rerender(<AuraLoop state="working" />);
    expect(resting.getAttribute('src')).toBe(before);
    expect(set).not.toHaveBeenCalled();
  });

  it('unmounting mid-crossfade leaves no timer and no listener behind', () => {
    vi.useFakeTimers();
    const added = vi.fn();
    const removed = vi.fn();
    const original = window.matchMedia;
    window.matchMedia = vi.fn(() => ({
      matches: false,
      addEventListener: added,
      removeEventListener: removed,
    })) as unknown as typeof window.matchMedia;
    try {
      const { rerender, unmount } = render(<AuraLoop state="idle" />);
      // jsdom queues two timers of its own when a video mounts; the swap and the unmount add none.
      const atMount = vi.getTimerCount();
      rerender(<AuraLoop state="working" />);
      const incoming = back();
      unmount();
      expect(vi.getTimerCount()).toBe(atMount);
      expect(added).toHaveBeenCalledTimes(1);
      expect(removed).toHaveBeenCalledWith('change', added.mock.calls[0]?.[1]);
      expect(() => fireEvent.playing(incoming)).not.toThrow();
    } finally {
      window.matchMedia = original;
      vi.useRealTimers();
    }
  });

  it('plays when matchMedia is missing', () => {
    const original = window.matchMedia;
    // @ts-expect-error — the environment under test has none
    delete window.matchMedia;
    try {
      render(<AuraLoop state="working" />);
      expect(play).toHaveBeenCalledTimes(1);
    } finally {
      window.matchMedia = original;
    }
  });

  it('shows posters only under reduced motion', () => {
    const original = window.matchMedia;
    window.matchMedia = vi.fn(() => ({
      matches: true,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })) as unknown as typeof window.matchMedia;
    try {
      render(<AuraLoop state="working" />);
      expect(play).not.toHaveBeenCalled();
    } finally {
      window.matchMedia = original;
    }
  });
});
