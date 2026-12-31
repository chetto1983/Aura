import { useCallback, useMemo, useState } from 'react';
import type { SidePanelSlot } from './sidePanelContext';

// Who has the browser's page in this window, told by its view (BrowserLiveView) to the chat: the
// card's line and picture, and Aura going on when the page is handed back.

type BrowserHands = Pick<
  SidePanelSlot,
  'drivenSession' | 'browserFreed' | 'handedBack' | 'browserDriven' | 'browserLeft' | 'handBack'
>;

interface Hands {
  readonly driven: string | null;
  readonly freed: number;
  readonly given: {
    readonly conversationId: string;
    readonly session: string;
    readonly seq: number;
  } | null;
}

function free(hands: Hands, session: string): Hands {
  return {
    ...hands,
    driven: hands.driven === session ? null : hands.driven,
    freed: hands.freed + 1,
  };
}

export function useBrowserHands(conversationId: string): BrowserHands {
  const [hands, setHands] = useState<Hands>({ driven: null, freed: 0, given: null });

  const browserDriven = useCallback((session: string, driving: boolean) => {
    setHands((now) => {
      if (driving) return { ...now, driven: session };
      return now.driven === session ? free(now, session) : now;
    });
  }, []);
  const browserLeft = useCallback((session: string) => {
    setHands((now) => free(now, session));
  }, []);
  // A page can be given back while the network is slow and the conversation changes: two of them
  // may well have a session of the same name.
  const handBack = useCallback(
    (session: string) => {
      setHands((now) => ({
        ...free(now, session),
        given: { conversationId, session, seq: (now.given?.seq ?? 0) + 1 },
      }));
    },
    [conversationId],
  );

  return useMemo(
    () => ({
      drivenSession: hands.driven,
      browserFreed: hands.freed,
      handedBack: hands.given?.conversationId === conversationId ? hands.given : null,
      browserDriven,
      browserLeft,
      handBack,
    }),
    [browserDriven, browserLeft, conversationId, handBack, hands],
  );
}
