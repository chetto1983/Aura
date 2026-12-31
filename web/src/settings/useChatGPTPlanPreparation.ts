import { useCallback, useEffect, useRef } from 'react';
import { leaveChatGPTPlanLogin, prepareChatGPTPlanLogin } from './chatgptPlanApi';

// One after the other, a Settings remount included: a leave that overtook its prepare would leave
// the browser open, and one that overtook the next page's prepare would close it. A failure is
// nobody's news: the press then opens a browser of its own.
let requests: Promise<void> = Promise.resolve();

function inTurn(send: () => Promise<void>) {
  requests = requests.then(send).catch(() => undefined);
}

/**
 * Has the server open the sign-in's browser while its button is `wanted` and the tab is looked at:
 * once when it becomes wanted, and once each time the person comes back to the tab. The browser
 * closes when the page leaves. Returns what the press calls to say that the browser is now its own.
 */
export function useChatGPTPlanPreparation(wanted: boolean): () => void {
  const prepared = useRef(false);

  useEffect(() => {
    if (!wanted) return undefined;
    const prepare = () => {
      if (document.visibilityState !== 'visible') return;
      prepared.current = true;
      inTurn(prepareChatGPTPlanLogin);
    };
    prepare();
    document.addEventListener('visibilitychange', prepare);
    return () => {
      document.removeEventListener('visibilitychange', prepare);
    };
  }, [wanted]);

  useEffect(() => {
    const leave = (send: (request: () => Promise<void>) => void) => {
      if (!prepared.current) return;
      prepared.current = false;
      send(leaveChatGPTPlanLogin);
    };
    // A page on its way out cannot wait for its turn.
    const onPageHide = () => {
      leave((request) => {
        request().catch(() => undefined);
      });
    };
    window.addEventListener('pagehide', onPageHide);
    return () => {
      window.removeEventListener('pagehide', onPageHide);
      leave(inTurn);
    };
  }, []);

  return useCallback(() => {
    prepared.current = false;
  }, []);
}
