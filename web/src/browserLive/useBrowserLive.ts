import { useCallback, useEffect, useRef, useState } from 'react';
import { parseRelayLine, touchEvent, type FrameMeta } from './liveInput';

type LivePhase = 'connecting' | 'live' | 'ended';

interface LiveState {
  phase: LivePhase;
  frame: string | null;
  meta: FrameMeta | null;
  url: string;
  /** Why the view ended: the relay's own reason, `taken_over`, or `disconnected`. */
  reason: string;
  /**
   * True while the server holds the page for this viewer: the agent's writes to the session are
   * refused until `release()` or the view closes (prd.md §12, "The operator takes the browser
   * over").
   */
  driving: boolean;
}

/** The size asked for the page, in CSS pixels, and whether a finger will be on it. */
export interface ViewSize {
  readonly width: number;
  readonly height: number;
  readonly touch: boolean;
}

export type LiveEvent = Readonly<Record<string, unknown>>;

interface Post {
  readonly route: 'input' | 'view' | 'control';
  readonly body: LiveEvent;
  readonly done?: (accepted: boolean) => void;
}

const initial: LiveState = {
  phase: 'connecting',
  frame: null,
  meta: null,
  url: '',
  reason: '',
  driving: false,
};

function ended(state: LiveState, reason: string): LiveState {
  return state.phase === 'ended' ? state : { ...state, phase: 'ended', reason, driving: false };
}

function sessionPath(session: string): string {
  return `/api/browser/sessions/${encodeURIComponent(session)}`;
}

/** A finger's position and the page's size matter only as they are now: a newer one takes the
 *  place of the one still waiting. Whatever comes between two of them keeps its order. */
function replaces(next: Post, last: Post | undefined): boolean {
  if (last?.route !== next.route) return false;
  if (next.route === 'view') return true;
  return next.body.eventType === 'touchMove' && last.body.eventType === 'touchMove';
}

async function refusal(res: Response): Promise<unknown> {
  try {
    return ((await res.json()) as { error?: unknown } | null)?.error;
  } catch {
    return undefined;
  }
}

/**
 * Watches one agent-browser session of the caller's own box and returns what a viewer may do with
 * it. The server keys the viewer on identity + session, so this page can only ever reach the
 * signed-in user's browser; opening a second viewer ends this one. Input is accepted only between
 * `take()` and `release()`. The page's size needs no control, and `resize(null)` gives the page
 * its own back.
 */
export function useBrowserLive(session: string): {
  state: LiveState;
  send: (event: LiveEvent) => void;
  take: () => Promise<boolean>;
  release: () => void;
  resize: (size: ViewSize | null) => void;
} {
  // Mount it under key={session}: state starts fresh per session without a reset in an effect.
  const [state, setState] = useState<LiveState>(() =>
    typeof EventSource === 'function' ? initial : ended(initial, 'unsupported'),
  );

  useEffect(() => {
    if (typeof EventSource !== 'function') return undefined;
    const source = new EventSource(`${sessionPath(session)}/stream`);
    const onMessage = (event: MessageEvent) => {
      if (typeof event.data !== 'string') return;
      const msg = parseRelayLine(event.data);
      if (msg.kind === 'frame')
        setState((s) => ({ ...s, phase: 'live', frame: msg.src, meta: msg.meta }));
      else if (msg.kind === 'url') setState((s) => ({ ...s, url: msg.url }));
      else if (msg.kind === 'error') {
        source.close();
        setState((s) => ended(s, msg.reason));
      }
    };
    const onError = () => {
      source.close();
      setState((s) => ended(s, 'disconnected'));
    };
    source.addEventListener('message', onMessage);
    source.addEventListener('error', onError);
    return () => {
      source.removeEventListener('message', onMessage);
      source.removeEventListener('error', onError);
      source.close();
    };
  }, [session]);

  // One POST at a time: two in flight on separate connections can land out of order, and
  // keystrokes that swap places type the wrong word.
  const waiting = useRef<Post[]>([]);
  const delivering = useRef(false);
  const post = useCallback(
    (next: Post) => {
      const deliver = async ({ route, body, done }: Post) => {
        const res = await fetch(`${sessionPath(session)}/${route}`, {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }).catch(() => null);
        const accepted = res?.ok === true;
        if (accepted && route === 'control')
          setState((s) => (s.phase === 'ended' ? s : { ...s, driving: body.held === true }));
        // A size that is refused leaves the page as it is, and nothing is said.
        if (res?.status === 409 && route !== 'view') {
          const handedBack = (await refusal(res)) === 'not_in_control';
          setState((s) => (handedBack ? { ...s, driving: false } : ended(s, 'taken_over')));
        }
        done?.(accepted);
      };
      const deliverAll = async () => {
        delivering.current = true;
        for (let head = waiting.current.shift(); head; head = waiting.current.shift())
          await deliver(head);
        delivering.current = false;
      };
      if (replaces(next, waiting.current.at(-1))) waiting.current.pop();
      waiting.current.push(next);
      if (!delivering.current) void deliverAll();
    },
    [session],
  );

  const touching = useRef(false);
  const send = useCallback(
    (event: LiveEvent) => {
      if (event.type === 'input_touch')
        touching.current = event.eventType === 'touchStart' || event.eventType === 'touchMove';
      post({ route: 'input', body: event });
    },
    [post],
  );
  const take = useCallback(
    () =>
      new Promise<boolean>((resolve) => {
        post({ route: 'control', body: { held: true }, done: resolve });
      }),
    [post],
  );
  // Queued behind any input still in flight. A finger still down is lifted first: nothing this
  // viewer sends reaches the page afterwards, and it would stay pressed.
  const release = useCallback(() => {
    if (touching.current) send(touchEvent('touchCancel', [], performance.now()));
    post({ route: 'control', body: { held: false } });
  }, [post, send]);
  const resize = useCallback(
    (size: ViewSize | null) => {
      post({ route: 'view', body: size === null ? { reset: true } : { ...size } });
    },
    [post],
  );

  return { state, send, take, release, resize };
}
