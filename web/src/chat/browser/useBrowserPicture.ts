// The card's picture of the page (prd.md §12): one frame, asked when something says the page may
// have changed, never on a timer, and only while the tab is in sight. The server answers from the
// running browser alone, so asking starts nothing.

import { useCallback, useEffect, useState, useSyncExternalStore } from 'react';

interface Answer {
  /** The conversation and session it was asked for: it is shown for no other. */
  readonly target: string;
  readonly url?: string;
  /** `gone`: there is no browser. `held`: a person has the control. */
  readonly state?: 'gone' | 'held' | undefined;
}

/** A view that closes hands the page back in posts that may arrive after the picture is asked. */
const HAND_BACK_MS = 1500;

function subscribe(changed: () => void): () => void {
  document.addEventListener('visibilitychange', changed);
  return () => {
    document.removeEventListener('visibilitychange', changed);
  };
}

const inSight = () => document.visibilityState === 'visible';

async function ask(session: string, signal: AbortSignal) {
  try {
    const res = await fetch(`/api/browser/sessions/${encodeURIComponent(session)}/picture`, {
      credentials: 'same-origin',
      cache: 'no-store',
      signal,
    });
    if (res.status === 404) return { state: 'gone' as const };
    if (res.status === 409) return { state: 'held' as const };
    if (!res.ok || !res.headers.get('Content-Type')?.startsWith('image/')) return {};
    return { picture: await res.blob() };
  } catch {
    return {};
  }
}

/** `moment` changes when the page may have; `viewOpen` says this window shows the session. */
export function useBrowserPicture(
  session: string | null,
  conversationId: string,
  moment: string,
  viewOpen: boolean,
): { url?: string; state?: Answer['state']; drop: () => void } {
  const target = session === null ? '' : `${conversationId}/${session}`;
  const visible = useSyncExternalStore(subscribe, inSight);
  const [answer, setAnswer] = useState<Answer>({ target: '' });

  useEffect(() => {
    if (!visible || session === null) return undefined;
    const abort = new AbortController();
    let retry: number | undefined;
    const look = async (again: boolean) => {
      const { picture, state } = await ask(session, abort.signal);
      if (abort.signal.aborted) return;
      setAnswer({ target, state, ...(picture ? { url: URL.createObjectURL(picture) } : {}) });
      if (state === 'held' && again)
        retry = window.setTimeout(() => void look(false), HAND_BACK_MS);
    };
    void look(!viewOpen);
    return () => {
      abort.abort();
      window.clearTimeout(retry);
    };
  }, [visible, session, target, moment, viewOpen]);

  const { url } = answer;
  useEffect(
    () => () => {
      if (url !== undefined) URL.revokeObjectURL(url);
    },
    [url],
  );
  const drop = useCallback(() => {
    setAnswer(({ target: asked }) => ({ target: asked }));
  }, []);

  return answer.target === target ? { ...answer, drop } : { drop };
}
