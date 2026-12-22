import { vi } from 'vitest';
import type { ComponentProps, ReactElement } from 'react';
import { act, render } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { OPENING_PAUSE_MS } from '../openingPause';
import type { Approval } from '../useApprovals';
import { RequestCard } from './ThreadCards';

export function approval(
  over: Partial<Approval> & Pick<Approval, 'token' | 'conversation_id'>,
): Approval {
  return {
    kind: 'clarification',
    question: 'Which city should I check?',
    priority: 0,
    ...over,
  };
}

export interface ResolveCall {
  readonly url: string;
  readonly body: { action: string; content?: string };
}

// A fetch double that records the resolve POSTs (so the verb + content payload can
// be asserted). Resolve answers 200 + the ResolveDirective (Phase A); `outcome` scripts the
// runner's verdict, `fail` makes resolve 403/500 instead.
export function stubResolve(calls: ResolveCall[], fail = false, outcome = 'continue') {
  return vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
    if (url.includes('/resolve') && init?.method === 'POST') {
      const body = JSON.parse(init.body as string) as { action: string; content?: string };
      calls.push({ url, body });
      if (fail) return Promise.resolve(new Response('forbidden', { status: 403 }));
      return Promise.resolve(
        new Response(JSON.stringify({ outcome, remaining: 0 }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      );
    }
    // /agent/run re-drive (continue-after-resume) + approvals poll → benign 200.
    return Promise.resolve(new Response('[]', { status: 200 }));
  });
}

export function withClient(ui: ReactElement): ReactElement {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return <QueryClientProvider client={client}>{ui}</QueryClientProvider>;
}

/** Renders one request, past the pause in which a card that opened by itself takes no answer. */
export function renderCard(props: ComponentProps<typeof RequestCard>) {
  vi.useFakeTimers();
  const view = render(withClient(<RequestCard {...props} />));
  act(() => {
    vi.advanceTimersByTime(OPENING_PAUSE_MS);
  });
  vi.useRealTimers();
  return view;
}
