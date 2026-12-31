import { act, createEvent, fireEvent } from '@testing-library/react';
import { vi } from 'vitest';
import { DESKTOP_QUERY, TOUCH_QUERY } from '../shell/mediaQueries';
import { FakeEventSource } from './fakeEventSource';
import { mediaQueryList } from './mediaQuery';

// What the live view of the browser talks to, for its tests: the stream, the posts, the space the
// page has on the screen and the kind of screen it is.

export interface Posted {
  readonly route: string;
  readonly body: Record<string, unknown>;
}

const observers = new Set<(entries: ResizeObserverEntry[]) => void>();

class FakeResizeObserver {
  constructor(private readonly callback: (entries: ResizeObserverEntry[]) => void) {}
  observe() {
    observers.add(this.callback);
  }
  unobserve() {
    observers.delete(this.callback);
  }
  disconnect() {
    observers.delete(this.callback);
  }
}

/** Installs the fakes; `vi.unstubAllGlobals()` takes them away. */
export function stubLiveBrowser(screen: { readonly desktop: boolean; readonly touch: boolean }) {
  FakeEventSource.instances = [];
  observers.clear();
  const kind = { ...screen };
  const answers = (query: string) =>
    (query === DESKTOP_QUERY && kind.desktop) || (query === TOUCH_QUERY && kind.touch);
  const posts: Posted[] = [];
  const viewers: (string | null)[] = [];
  const kept: string[] = [];
  const reply = vi.fn((_post: Posted): Promise<Response> | Response => {
    return new Response(null, { status: 204 });
  });
  vi.stubGlobal('EventSource', FakeEventSource);
  vi.stubGlobal('ResizeObserver', FakeResizeObserver);
  vi.stubGlobal('matchMedia', (query: string) => mediaQueryList(query, answers(query)));
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init: RequestInit) => {
      const { pathname, searchParams } = new URL(url, 'https://aura.test');
      const post = {
        route: pathname.slice(pathname.lastIndexOf('/') + 1),
        body: JSON.parse(init.body as string) as Record<string, unknown>,
      };
      posts.push(post);
      viewers.push(searchParams.get('viewer'));
      if (init.keepalive === true) kept.push(post.route);
      return Promise.resolve(reply(post));
    }),
  );
  return {
    posts,
    /** The viewer each post was made for. */
    viewers,
    /** The routes of the posts that outlive the page. */
    kept,
    reply,
    /** The bodies posted to one route, oldest first; events that went out together one by one. */
    sent: (route: string) =>
      posts
        .filter((post) => post.route === route)
        .flatMap(({ body }) => (body.events as Record<string, unknown>[] | undefined) ?? [body]),
  };
}

export function refused(error: string): Response {
  return new Response(JSON.stringify({ error }), { status: 409 });
}

function stream(): FakeEventSource {
  const source = FakeEventSource.instances.at(-1);
  if (source === undefined) throw new Error('the view opened no stream');
  return source;
}

/** One line of the relay, as the view's newest stream receives it. */
export function line(data: Record<string, unknown>): void {
  act(() => {
    stream().message(data);
  });
}

const met = new WeakSet<FakeEventSource>();

/** The stream's first line: the viewer's name, and whether the page is already in its hands. */
export function meet(held = false, viewer = `viewer-${String(FakeEventSource.instances.length)}`) {
  met.add(stream());
  line({ type: 'control', held, viewer });
}

/** A frame, after the line every stream begins with. */
export function frame(deviceWidth = 1280): void {
  if (!met.has(stream())) meet();
  line({ type: 'frame', data: 'AAAA', metadata: { deviceWidth, deviceHeight: 720 } });
}

/** The page goes out of sight, as when the phone shows another app, or comes back. */
export function show(state: DocumentVisibilityState): void {
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue(state);
  act(() => {
    document.dispatchEvent(new Event('visibilitychange'));
  });
}

export function dropStream(): void {
  act(() => {
    stream().fail();
  });
}

/** The space for the page has a new size. */
export function resizeSpace(width: number, height: number): void {
  act(() => {
    for (const callback of observers)
      callback([{ contentRect: DOMRect.fromRect({ width, height }) } as ResizeObserverEntry]);
  });
}

/** Lays the picture out at the left top corner of the window. */
export function layOut(picture: HTMLElement, width: number, height: number): void {
  picture.getBoundingClientRect = () => DOMRect.fromRect({ width, height });
}

type FingerEvent = 'pointerDown' | 'pointerMove' | 'pointerUp' | 'pointerCancel';

/** One event of a finger. Returns false when the view cancelled it. */
export function finger(
  target: HTMLElement,
  event: FingerEvent,
  clientX: number,
  clientY: number,
  pointerId = 7,
): boolean {
  return fireEvent[event](target, { pointerId, pointerType: 'touch', clientX, clientY });
}

/** The same at a time of the finger's own clock, in milliseconds. */
export function fingerAt(
  time: number,
  target: HTMLElement,
  event: FingerEvent,
  clientX: number,
  clientY: number,
): void {
  const touch = createEvent[event](target, {
    pointerId: 7,
    pointerType: 'touch',
    clientX,
    clientY,
  });
  Object.defineProperty(touch, 'timeStamp', { value: time });
  fireEvent(target, touch);
}

/** Lets the posts already queued go out one after the other. */
export async function settlePosts(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 40; i += 1) await Promise.resolve();
  });
}
