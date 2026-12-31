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

/** `moment` changes when the page may have; `held` says that this window's view has the page in the
 *  person's hands, when the server has no picture to give. */
export function useBrowserPicture(
  session: string | null,
  conversationId: string,
  moment: string,
  held: boolean,
): { url?: string; state?: Answer['state']; drop: () => void } {
  const target = session === null ? '' : `${conversationId}/${session}`;
  const visible = useSyncExternalStore(subscribe, inSight);
  const [answer, setAnswer] = useState<Answer>({ target: '' });

  useEffect(() => {
    if (!visible || session === null || held) return undefined;
    const abort = new AbortController();
    const look = async () => {
      const { picture, state } = await ask(session, abort.signal);
      if (abort.signal.aborted) return;
      setAnswer({ target, state, ...(picture ? { url: URL.createObjectURL(picture) } : {}) });
    };
    void look();
    return () => {
      abort.abort();
    };
  }, [visible, session, target, moment, held]);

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

  if (held) return { state: 'held', drop };
  return answer.target === target ? { ...answer, drop } : { drop };
}
