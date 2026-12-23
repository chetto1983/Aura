import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { MODES, type SurfaceIntent } from './modes';

const SURFACE_KEY = 'aura.shell.surface';

function knownSurface(value: unknown): SurfaceIntent | undefined {
  return MODES.find((mode) => mode === value);
}

function storedSurface(): SurfaceIntent {
  try {
    return knownSurface(localStorage.getItem(SURFACE_KEY)) ?? 'chat';
  } catch {
    return 'chat';
  }
}

function storeSurface(surface: SurfaceIntent) {
  try {
    localStorage.setItem(SURFACE_KEY, surface);
  } catch {
    // Storage is optional; the history entry still names the page.
  }
}

/** Documents is the one page with addresses of its own. */
export function isDocumentsAddress(address: string): boolean {
  return /^\/documents($|[/?#])/.test(address);
}

function stateKeys(state: unknown): { readonly surface?: unknown } {
  return typeof state === 'object' && state !== null ? state : {};
}

/** The history state of an entry that shows `surface`, with whatever else the entry held. */
function withSurface(state: unknown, surface: SurfaceIntent) {
  return { ...stateKeys(state), surface };
}

/**
 * The cockpit's page. Documents has addresses; every other page is named in the history entry, so
 * Back and Forward move between pages while the address stays. `modes` is what this identity may
 * see; while `loading` says that is not known yet, a page outside them is `unjudged`: named, for
 * the shell to show as loading, and not to be mounted.
 */
export function useRoutedSurface(modes: readonly SurfaceIntent[] = MODES, loading = false) {
  const location = useLocation();
  const navigate = useNavigate();
  const address = `${location.pathname}${location.search}${location.hash}`;
  const inDocuments = isDocumentsAddress(location.pathname);
  const stated = inDocuments ? undefined : knownSurface(stateKeys(location.state).surface);

  // For an entry that names no page: the last one an entry named or a person asked for. A cockpit
  // opened on a conversation's address that names none (a tapped notification, a link) starts on
  // the chat.
  const [memory, setMemory] = useState(() => ({
    stated,
    page: stated ?? (location.pathname.startsWith('/c/') ? 'chat' : storedSurface()),
  }));
  if (stated !== memory.stated) setMemory({ stated, page: stated ?? memory.page });

  const asked = stated ?? memory.page;
  // A blocked router transition must leave the document (and its dirty editor) mounted.
  const wanted = inDocuments ? 'documents' : asked === 'documents' ? 'chat' : asked;
  const unjudged = loading && !modes.includes(wanted);
  const surface: SurfaceIntent = unjudged || modes.includes(wanted) ? wanted : 'chat';

  const restoring = useRef(
    location.pathname === '/' && stated === undefined && memory.page === 'documents',
  );
  // By entry, not by effect run: a second run (StrictMode) would put this render's address back
  // over the one a one-shot link has just cleaned. And as soon as the entry renders, without
  // waiting for `loading`: a later replace would undo whatever navigation had started meanwhile.
  // So it names the page asked for, and the gate judges it at every render.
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
    if (!loading) storeSurface(surface);
  }, [loading, surface]);

  const setSurface = useCallback(
    (next: SurfaceIntent, path?: string, options?: { readonly replace?: boolean }) => {
      const page = modes.includes(next) ? next : 'chat';
      // Entering Documents, or leaving it, needs an address even when the caller names none.
      const own = (page === 'documents') === inDocuments;
      const to = path ?? (own ? address : page === 'documents' ? '/documents' : '/');
      setMemory((current) => ({ ...current, page }));
      if (page === surface && to === address) return;
      const replace = options?.replace ?? false;
      // The router renders in a transition by default, which holds the old page until the new
      // one's code arrives: a second tap would then be judged against the page before. Callers
      // inside effects always pass `replace`, because React cannot flush inside an effect.
      void navigate(to, {
        replace,
        flushSync: !replace,
        state: withSurface(location.state, page),
      });
    },
    [address, inDocuments, location.state, modes, navigate, surface],
  );

  const onDocuments = useRef(inDocuments);
  useLayoutEffect(() => {
    onDocuments.current = inDocuments;
  }, [inDocuments]);
  // For an address that changes once a request answers, when the person may be elsewhere: the
  // entry names no page, so the one shown by then is stamped on it. Documents keeps its address.
  const showAddress = useCallback(
    (path: string, options?: { readonly replace?: boolean }) => {
      if (!onDocuments.current) void navigate(path, options);
    },
    [navigate],
  );

  return { surface, unjudged, setSurface, showAddress };
}
