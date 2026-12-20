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

  it('unmounting mid-crossfade leaves nothing running', () => {
    const timers = vi.spyOn(window, 'setTimeout');
    const { rerender, unmount } = render(<AuraLoop state="idle" />);
    rerender(<AuraLoop state="working" />);
    const incoming = back();
    unmount();
    expect(() => fireEvent.playing(incoming)).not.toThrow();
    expect(timers).not.toHaveBeenCalled();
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
