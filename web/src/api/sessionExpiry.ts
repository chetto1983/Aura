// Pages that work without a session and render a 401 themselves.
const PUBLIC_PAGE_PREFIXES = ['/login', '/s/', '/shared/'];

// The WWW-Authenticate value the server's auth gate puts on the 401 that means the
// request has no live session (sessionChallenge, internal/agui/auth.go).
const SESSION_CHALLENGE = 'Session';

/** Why this page expects its session to end; the login page says so instead of "expired". */
export type SessionEndReason = 'password_changed';

// The request each reason's session end comes from. That request's own Session-401 means the
// session was gone before it ran, so it ended nothing: the person is told it expired.
const ENDED_BY: Record<SessionEndReason, string> = {
  password_changed: 'POST /api/me/password',
};

// Module state, so it lives only in this page: another tab, or this one after a reload, never
// inherits it.
let sessionEndReason: SessionEndReason | null = null;

/**
 * Says the session is about to end on purpose, before the request that ends it is sent: the
 * server ends it inside that request, so another request can meet the 401 first. Returns the
 * function that withdraws the reason, for when the request fails.
 */
export function expectSessionEnd(reason: SessionEndReason): () => void {
  sessionEndReason = reason;
  return () => {
    sessionEndReason = null;
  };
}

/**
 * A new session started in this page. Whatever ended the previous one says nothing about it. A
 * sign-out during the change's notice leaves by a router navigation, so the reason is still set.
 */
export function forgetSessionEnd(): void {
  sessionEndReason = null;
}

/**
 * Sends the person to the login page as soon as the server says their session is gone.
 * Only the auth gate's 401 says that: it carries the session challenge. Other 401s
 * arrive while the session is valid (the calendar not yet authorized, an upstream
 * refusal relayed, Authula refusing a sign-in) and stay with their callers. Before
 * this, each panel showed its own error and only a manual reload reached /login.
 */
export function installSessionExpiryRedirect(): void {
  const nativeFetch = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const response = await nativeFetch(input, init);
    if (endsSession(response) && isSameOrigin(input) && !onPublicPage()) {
      window.location.assign(loginPathAfter(input, init));
    }
    return response;
  };
}

function loginPathAfter(input: RequestInfo | URL, init?: RequestInit): string {
  const reason = sessionEndReason;
  if (reason === null || requestLine(input, init) === ENDED_BY[reason]) {
    return expiredLoginPath(window.location);
  }
  return `/login?${reason}=1`;
}

function endsSession(response: Response): boolean {
  return response.status === 401 && response.headers.get('WWW-Authenticate') === SESSION_CHALLENGE;
}

function requestURL(input: RequestInfo | URL): URL {
  const rawURL = input instanceof Request ? input.url : input instanceof URL ? input.href : input;
  return new URL(rawURL, window.location.href);
}

function requestLine(input: RequestInfo | URL, init?: RequestInit): string {
  const method = init?.method ?? (input instanceof Request ? input.method : 'GET');
  return `${method.toUpperCase()} ${requestURL(input).pathname}`;
}

function isSameOrigin(input: RequestInfo | URL): boolean {
  return requestURL(input).origin === window.location.origin;
}

function onPublicPage(): boolean {
  const path = window.location.pathname;
  return PUBLIC_PAGE_PREFIXES.some((prefix) => path === prefix || path.startsWith(prefix));
}

export function expiredLoginPath(location: Pick<Location, 'pathname' | 'search'>): string {
  const params = new URLSearchParams({ expired: '1' });
  const back = `${location.pathname}${location.search}`;
  if (back !== '/') {
    params.set('next', back);
  }
  return `/login?${params.toString()}`;
}

/**
 * The path LoginPage returns to. Only a path on this origin is accepted, so a crafted
 * ?next= cannot send a freshly signed-in person somewhere else.
 */
export function safeReturnPath(raw: string | null): string {
  if (raw === null || !raw.startsWith('/') || raw.startsWith('//') || raw.startsWith('/\\')) {
    return '/';
  }
  return raw.startsWith('/login') ? '/' : raw;
}
