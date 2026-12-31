import { vi } from 'vitest';
import type { ComponentProps, ReactElement } from 'react';
import { act, render } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { OPENING_PAUSE_MS } from '../openingPause';
import { POLICY_TOOLS_KEY } from '../useApprovalPolicies';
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

export const MAIL_TOOL = 'mail__send_message';

/** A tool call the gateway parked, as GET /api/approvals lists it. */
export function gated(token: string, args: string, over: Partial<Approval> = {}): Approval {
  return approval({
    token,
    conversation_id: 'conv',
    kind: 'approval',
    question: 'Approve?',
    title: 'Send a message',
    recipients: 'anna@x.test',
    tool_call_id: token,
    options: ['once', 'session', 'always'].map((scope) => ({
      label: scope,
      value: `gateway_scope:${scope}:${MAIL_TOOL}`,
    })),
    presentation: {
      key: 'approval.gateway.mutation',
      params: { tool: MAIL_TOOL, risk: 'destructive', args },
    },
    ...over,
  });
}

/** A mail whose subject and body may be corrected. */
export function mail(token: string, subject = 'Offerta', body = 'Ciao,\n  saluti'): Approval {
  return gated(token, `to: anna@x.test\nsubject: ${subject}\nbody: ${body}`, {
    message: { fields: ['subject', 'body'], subject },
  });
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

/** A client that knows the agent's tools, as the chat's does before a card arrives: the mail server
 * has its name on the connectors' page. */
export function cardClient(): QueryClient {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  client.setQueryData(
    [POLICY_TOOLS_KEY],
    [{ name: MAIL_TOOL, title: 'Send a message', server: { en: 'Mail', it: 'Posta' } }],
  );
  return client;
}

export function withClient(ui: ReactElement): ReactElement {
  const client = cardClient();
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
