import { useCallback, useEffect, useRef, useState } from 'react';
import { parseRelayLine, touchEvent, type FrameMeta } from './liveInput';
import { openPosts, sessionPath, type LiveEvent, type LivePosts, type Post } from './livePosts';
import type { PageFields } from './softKeyboard';
import { inSight } from '@/lib/inSight';

type LivePhase = 'connecting' | 'live' | 'ended';

/** What the person has pressed in the bar and the server has not answered yet. */
type Press = 'take' | 'handBack' | 'back';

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
   * over"). It changes when the server has said so.
   */
  driving: boolean;
  pending: Press | null;
  /** What never got there: the last press, or some of what was typed. */
  missed: 'press' | 'text' | null;
  /** Where the page takes text, told only while a finger drives it; null when nobody can say. */
  fields: PageFields | null;
}

/** The size asked for the page, in CSS pixels, and whether a finger will be on it. */
export interface ViewSize {
  readonly width: number;
  readonly height: number;
  readonly touch: boolean;
}

const initial: LiveState = {
  phase: 'connecting',
  frame: null,
  meta: null,
  url: '',
  reason: '',
  driving: false,
  pending: null,
  missed: null,
  fields: null,
};

/** The page is no longer this person's, and nothing more is told of its fields. */
function letGo(state: LiveState): LiveState {
  return { ...state, driving: false, fields: null };
}

function ended(state: LiveState, reason: string): LiveState {
  if (state.phase === 'ended') return state;
  return { ...letGo(state), phase: 'ended', reason, pending: null, missed: null };
}

/** They have seen that text was lost, and go back to the page. */
const touches = ({ eventType }: LiveEvent) =>
  eventType === 'touchStart' || eventType === 'mousePressed';

const forget = (missed: 'press' | 'text') => (state: LiveState) =>
  state.missed === missed ? { ...state, missed: null } : state;

/**
 * Watches one agent-browser session of the caller's own box and returns what a viewer may do with
 * it. The server keys the viewer on identity + session, so this page can only ever reach the
 * signed-in user's browser; opening a second viewer ends this one. Input is accepted only between
 * `take()` and `release()`. The page's size needs no control, and `resize(null)` gives the page
 * its own back.
 *
 * The server keeps a page in control for two minutes after its stream drops, so a phone that went to
 * another app finds it as it was: a view that comes back into sight opens its stream again by itself,
 * once. It names the viewer it was, and the server gives it no page that another window has by now:
 * only `reopen()`, a press, takes that. `leave()` says that nobody comes back.
 */
export function useBrowserLive(session: string): {
  state: LiveState;
  send: (event: LiveEvent) => void;
  take: () => void;
  /** Resolves once the server has the page back, or false when it has not. */
  release: () => Promise<boolean>;
  back: () => void;
  resize: (size: ViewSize | null, done?: (accepted: boolean) => void) => void;
  reopen: () => void;
  leave: () => Promise<boolean> | null;
} {
  // Mount it under key={session}: state starts fresh per session without a reset in an effect.
  const [state, setState] = useState<LiveState>(() =>
    typeof EventSource === 'function' ? initial : ended(initial, 'unsupported'),
  );
  const [attempt, setAttempt] = useState({ count: 0, after: '' });
  const stream = useRef<EventSource | null>(null);
  /** The posts of the viewer the server named last, whether its stream still runs or not. */
  const posts = useRef<LivePosts | null>(null);
  /** That viewer's name. */
  const name = useRef('');
  /** The touch that may still press the page: until its end has arrived, it does. */
  const touching = useRef<LiveEvent | null>(null);
  /** Who waits to know whether the page has been given back. */
  const handing = useRef<((given: boolean) => void) | null>(null);
  /** The stream has dropped, and the view has not come back into sight since. */
  const dropped = useRef(false);
  /** The view came back into sight, and may open its stream again once by itself. */
  const spare = useRef(false);

  const settleHanding = useCallback((given: boolean) => {
    handing.current?.(given);
    handing.current = null;
  }, []);

  const openAgain = useCallback((after: string) => {
    dropped.current = false;
    spare.current = false;
    setState((s) => ({ ...s, phase: 'connecting', reason: '' }));
    setAttempt(({ count }) => ({ count: count + 1, after }));
  }, []);
  const reopen = useCallback(() => {
    openAgain('');
  }, [openAgain]);

  useEffect(() => {
    if (typeof EventSource !== 'function') return undefined;
    const after = attempt.after === '' ? '' : `?after=${encodeURIComponent(attempt.after)}`;
    const source = new EventSource(`${sessionPath(session)}/stream${after}`);
    stream.current = source;
    const end = (reason: string) => {
      source.close();
      setState((s) => ended(s, reason));
    };
    // The stream's first line: who this viewer is, and whether the page is already in its hands. A
    // press the last viewer had no answer to is answered by it.
    const meet = (viewer: string, held: boolean) => {
      posts.current?.quit();
      name.current = viewer;
      posts.current = openPosts(
        session,
        viewer,
        (error) => {
          if (error === 'not_in_control') setState(letGo);
          else end('taken_over');
        },
        () => {
          setState((s) => (s.phase === 'ended' ? s : { ...s, missed: 'text' }));
        },
      );
      touching.current = null;
      settleHanding(!held);
      setState((s) => ({ ...(held ? { ...s, driving: true } : letGo(s)), pending: null }));
    };
    const onMessage = (event: MessageEvent) => {
      if (typeof event.data !== 'string') return;
      const msg = parseRelayLine(event.data);
      if (msg.kind === 'control') meet(msg.viewer, msg.held);
      else if (msg.kind === 'frame')
        setState((s) => ({ ...s, phase: 'live', frame: msg.src, meta: msg.meta }));
      else if (msg.kind === 'url') setState((s) => ({ ...s, url: msg.url }));
      else if (msg.kind === 'fields') setState((s) => ({ ...s, fields: msg.fields }));
      else if (msg.kind === 'error') end(msg.reason);
    };
    const onError = () => {
      if (spare.current && inSight()) {
        source.close();
        openAgain(name.current);
      } else {
        dropped.current = true;
        end('disconnected');
      }
    };
    source.addEventListener('message', onMessage);
    source.addEventListener('error', onError);
    return () => {
      source.removeEventListener('message', onMessage);
      source.removeEventListener('error', onError);
      source.close();
    };
  }, [attempt, openAgain, session, settleHanding]);

  useEffect(() => {
    const onSight = () => {
      if (!inSight()) return;
      if (dropped.current) openAgain(name.current);
      else spare.current = true;
    };
    document.addEventListener('visibilitychange', onSight);
    return () => {
      document.removeEventListener('visibilitychange', onSight);
    };
  }, [openAgain]);

  const post = useCallback((next: Post) => {
    if (posts.current === null) next.done?.(false);
    else posts.current.post(next);
  }, []);
  // The bar shows a press at once, and says so when it never got there.
  const press = useCallback(
    (
      pending: Press,
      next: Post,
      accept: (state: LiveState) => LiveState,
      done?: (accepted: boolean) => void,
    ) => {
      setState((s) => ({ ...s, pending, missed: null }));
      post({
        ...next,
        done: (accepted) => {
          setState((s) => {
            if (s.phase === 'ended') return s;
            const now = accepted ? accept(s) : s;
            return s.pending === pending
              ? { ...now, pending: null, missed: accepted ? now.missed : 'press' }
              : now;
          });
          done?.(accepted);
        },
      });
    },
    [post],
  );

  const send = useCallback(
    (event: LiveEvent) => {
      if (event.type === 'input_touch') touching.current = event;
      if (touches(event)) setState(forget('text'));
      const ends = event.eventType === 'touchEnd' || event.eventType === 'touchCancel';
      post({
        route: 'input',
        body: event,
        done: (accepted) => {
          if (!accepted) return;
          if (ends && touching.current === event) touching.current = null;
          setState(forget('press'));
        },
      });
    },
    [post],
  );
  const take = useCallback(() => {
    // The fields of a page just taken may be here before this answer.
    press('take', { route: 'control', body: { held: true } }, (s) => ({ ...s, driving: true }));
  }, [press]);
  // Queued behind any input still in flight. A finger still down is lifted first: nothing this
  // viewer sends reaches the page afterwards, and it would stay pressed.
  const release = useCallback(
    () =>
      new Promise<boolean>((resolve) => {
        handing.current = resolve;
        if (touching.current) send(touchEvent('touchCancel', [], 0));
        press('handBack', { route: 'control', body: { held: false } }, letGo, settleHanding);
      }),
    [press, send, settleHanding],
  );
  const back = useCallback(() => {
    press('back', { route: 'back', body: {} }, (s) => s);
  }, [press]);
  const resize = useCallback(
    (size: ViewSize | null, done?: (accepted: boolean) => void) => {
      post({ route: 'view', body: size === null ? { reset: true } : { ...size }, done });
    },
    [post],
  );
  /** Gives the page back, after what still waits to be sent. Null when there is nobody to tell, or
   *  it has been said. */
  const leave = useCallback(() => {
    const last = posts.current;
    posts.current = null;
    stream.current?.close();
    if (last === null) return null;
    return new Promise<boolean>((resolve) => {
      last.post({ route: 'view', body: { leave: true }, done: resolve });
    });
  }, []);

  return { state, send, take, release, back, resize, reopen, leave };
}
