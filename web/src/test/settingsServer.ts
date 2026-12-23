import { onlineManager } from '@tanstack/react-query';
import { vi } from 'vitest';
import { PHONE_QUERY } from '../shell/breakpoints';
import { mediaQueryList } from './mediaQuery';

/** The width the shell reads: a phone's, or a desktop's. */
export function servePhone(phone: boolean) {
  vi.stubGlobal('matchMedia', (query: string) =>
    mediaQueryList(query, phone && query === PHONE_QUERY),
  );
}

/** A browser that said it is offline: every request fails at once. Undo with goOnline. */
export function goOffline() {
  onlineManager.setOnline(false);
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.reject(new TypeError('Failed to fetch'))),
  );
}

export function goOnline() {
  onlineManager.setOnline(true);
}

type Answer = Record<string, unknown> | readonly unknown[] | number;

/**
 * Answers each path with its document, or with a status alone; a write is answered with its own
 * body over the document. Returns what was asked, method and path, and the bodies written.
 */
export function serveSettings(answers: Record<string, Answer>) {
  const asked: string[] = [];
  const written: [string, unknown][] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(input instanceof Request ? input.url : String(input), 'http://cockpit');
      const method = init?.method ?? 'GET';
      asked.push(`${method} ${url.pathname}`);
      const answer = answers[url.pathname];
      if (typeof answer === 'number') {
        return Promise.resolve(new Response('{}', { status: answer }));
      }
      let body: unknown = answer ?? {};
      if (method !== 'GET') {
        const change: unknown = JSON.parse(typeof init?.body === 'string' ? init.body : '{}');
        written.push([`${method} ${url.pathname}`, change]);
        body = { ...(answer as object | undefined), ...(change as object) };
        answers[url.pathname] = body as Record<string, unknown>;
      }
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
    }),
  );
  return { asked, written };
}
