import { vi } from 'vitest';
import type { ReactNode } from 'react';
import { render } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InlineApprovalCard } from '../InlineApprovalCard';
import type { Approval } from '../useApprovals';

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

function client() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
}

export function renderCard(props: {
  approval: Approval;
  isStreaming?: boolean;
  onResolved?: (resolution: unknown) => void;
  onResolutionStarted?: (resolution: unknown) => void;
  onResolutionFailed?: (resolution: unknown) => void;
}) {
  const qc = client();
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  );
  return render(
    <InlineApprovalCard
      approval={props.approval}
      {...(props.isStreaming !== undefined ? { isStreaming: props.isStreaming } : {})}
      {...(props.onResolved !== undefined ? { onResolved: props.onResolved } : {})}
      {...(props.onResolutionStarted !== undefined
        ? { onResolutionStarted: props.onResolutionStarted }
        : {})}
      {...(props.onResolutionFailed !== undefined
        ? { onResolutionFailed: props.onResolutionFailed }
        : {})}
    />,
    { wrapper: Wrapper },
  );
}
