import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { areaEntry, isAreaSurface, stateKeys } from './area/areaPages';
import { MODES, type SurfaceIntent } from './modes';

const SURFACE_KEY = 'aura.shell.surface';

function knownSurface(value: unknown): SurfaceIntent | undefined {
  return MODES.find((mode) => mode === value);
}

// Kept for the tab alone: a reload stays where it was, and Aura opened anew starts from the chat.
function storedSurface(): SurfaceIntent {
  try {
    return knownSurface(sessionStorage.getItem(SURFACE_KEY)) ?? 'chat';
  } catch {
    return 'chat';
  }
}

function storeSurface(surface: SurfaceIntent) {
  try {
    sessionStorage.setItem(SURFACE_KEY, surface);
    // Where it was kept until it outlived the tab.
    localStorage.removeItem(SURFACE_KEY);
  } catch {
    // Storage is optional; the history entry still names the page.
  }
}

/** Documents is the one page with addresses of its own. */
export function isDocumentsAddress(address: string): boolean {
  return /^\/documents($|[/?#])/.test(address);
}

/** An open document, which on a phone has a bar of its own in place of the shell's. */
export function isOpenDocument(address: string): boolean {
  return address.startsWith('/documents/document/');
}

/** The history state of an entry that shows `surface`, with whatever else the entry held. An
 * area's page goes once the surface changes, or it would come back open. */
function withSurface(state: unknown, surface: SurfaceIntent) {
  const keys = stateKeys(state);
  if (keys.surface === surface) return keys;
  const { page: _page, pageUnder: _under, ...kept } = keys;
  return { ...kept, surface };
}

/** The state of an entry whose address alone changes: a page of an area stays open. In an
 * entry added above it, what is below is that page and no longer its list. */
function withAddress(state: unknown, replace: boolean) {
  const keys = stateKeys(state);
  if (!isAreaSurface(keys.surface)) return undefined;
  if (replace) return keys;
  const { pageUnder: _under, ...kept } = keys;
  return kept;
}

/**
 * The props of a `<Link>` to a conversation from the entry at `from`. An entry that names no page
 * keeps the one shown, so it names the chat; and it is an entry of its own even at the address a
 * page without one still carries, so Back returns there. Only the chat already on that
 * conversation is replaced: a second entry would make one Back do nothing.
 */
export function conversationLink(
  conversationId: string,
  from: { readonly pathname: string; readonly state: unknown },
) {
  const to = `/c/${encodeURIComponent(conversationId)}`;
  return {
    to,
    state: withSurface(null, 'chat'),
    replace: from.pathname === to && stateKeys(from.state).surface === 'chat',
  };
}

/**
 * The cockpit's page. Documents has addresses; every other page is named in the history entry, so
 * Back and Forward move between pages while the address stays. `modes` is what this identity may
 * see: a page outside them is shown as the chat. Leaving Documents goes to `chatAddress`.
 */
export function useRoutedSurface(modes: readonly SurfaceIntent[] = MODES, chatAddress = '/') {
  const location = useLocation();
  const navigate = useNavigate();
  const address = `${location.pathname}${location.search}${location.hash}`;
  const inDocuments = isDocumentsAddress(location.pathname);
  const stated = inDocuments ? undefined : knownSurface(stateKeys(location.state).surface);

  // For an entry that names no page: the last one an entry named or a person asked for. A cockpit
  // opened on a conversation's address that names none (a tapped notification, a link) starts on
  // the chat.
  const onChat = location.pathname.startsWith('/c/') || location.pathname === '/new';
  const [memory, setMemory] = useState(() => ({
    stated,
    page: stated ?? (onChat ? 'chat' : storedSurface()),
  }));
  if (stated !== memory.stated) setMemory({ stated, page: stated ?? memory.page });

  const asked = stated ?? memory.page;
  // A blocked router transition must leave the document (and its dirty editor) mounted.
  const wanted = inDocuments ? 'documents' : asked === 'documents' ? 'chat' : asked;
  const surface: SurfaceIntent = modes.includes(wanted) ? wanted : 'chat';

  const restoring = useRef(
    location.pathname === '/' && stated === undefined && memory.page === 'documents',
  );
  // By entry, not by effect run: a second run (StrictMode) would put this render's address back
  // over the one a one-shot link has just cleaned. It names the page asked for, and `modes` judges
  // it at every render.
  const settled = useRef('');
  useEffect(() => {
    if (settled.current === location.key) return;
    settled.current = location.key;
    if (restoring.current) {
      restoring.current = false;
      void navigate('/documents', { replace: true });
    } else if (!inDocuments && stated === undefined) {
      void navigate(address, { replace: true, state: withSurface(location.state, wanted) });
    }
  }, [address, inDocuments, location, navigate, stated, wanted]);

  // What is shown, not what was asked for: a refused navigation is not the page to reopen.
  useEffect(() => {
    storeSurface(surface);
  }, [surface]);

  const setSurface = useCallback(
    (
      next: SurfaceIntent,
      path?: string,
      options?: {
        readonly replace?: boolean;
        /** The page of an area to open there (useOpenAreaPage). */
        readonly page?: string;
      },
    ) => {
      const page = modes.includes(next) ? next : 'chat';
      // Entering Documents, or leaving it, needs an address even when the caller names none.
      const own = (page === 'documents') === inDocuments;
      const to = path ?? (own ? address : page === 'documents' ? '/documents' : chatAddress);
      setMemory((current) => ({ ...current, page }));
      const asked = options?.page;
      const here = asked === undefined || stateKeys(location.state).page === asked;
      if (page === surface && to === address && here) return;
      const replace = options?.replace ?? false;
      // The router renders in a transition by default, which holds the old page until the new
      // one's code arrives: a second tap would then be judged against the page before. Callers
      // inside effects always pass `replace`, because React cannot flush inside an effect.
      void navigate(to, {
        replace,
        flushSync: !replace,
        state:
          asked === undefined || page !== next
            ? withSurface(location.state, page)
            : areaEntry(location.state, page, asked),
      });
    },
    [address, chatAddress, inDocuments, location.state, modes, navigate, surface],
  );

  const shown = useRef({ inDocuments, state: location.state as unknown });
  useLayoutEffect(() => {
    shown.current = { inDocuments, state: location.state };
  }, [inDocuments, location.state]);
  // For an address that changes once a request answers, when the person may be elsewhere: the
  // entry names no page, so the one shown by then is stamped on it. Documents keeps its address.
  const showAddress = useCallback(
    (path: string, options?: { readonly replace?: boolean }) => {
      if (shown.current.inDocuments) return;
      const state = withAddress(shown.current.state, options?.replace ?? false);
      void navigate(path, { ...options, state });
    },
    [navigate],
  );

  return { surface, setSurface, showAddress };
}
