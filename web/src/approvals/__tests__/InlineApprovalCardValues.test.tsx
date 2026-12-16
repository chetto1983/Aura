import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { render } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import { InlineApprovalCard } from '../InlineApprovalCard';
import type { Approval } from '../useApprovals';

// Spec 2026-12-16: the gateway card shows what it approves. A mail body keeps its lines, and a
// body written in HTML is shown as its text, never rendered.
const ARGS =
  'to: a@example.net\nsubject: Ciao\nbody: <b>riga 1</b><img src=x onerror="alert(1)">\nriga 2\npassword: ••••';

function gatewayApproval(): Approval {
  return {
    token: 't-mail',
    conversation_id: 'c-1',
    kind: 'approval',
    question: 'Approve mail__send_message?',
    priority: 0,
    options: [{ label: 'Approve once', value: 'gateway_scope:once:mail__send_message' }],
    presentation: {
      key: 'approval.gateway.mutation',
      params: { tool: 'mail__send_message', risk: 'destructive', args: ARGS },
    },
  };
}

function renderCard() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  );
  return render(<InlineApprovalCard approval={gatewayApproval()} />, { wrapper: Wrapper });
}

describe('InlineApprovalCard values', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('[]', { status: 200 }))),
    );
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("shows the body's lines and an HTML body as text", () => {
    const { container } = renderCard();
    const description = container.querySelector('[id$="-question"]');
    expect(description?.textContent).toContain(`args: ${ARGS}`);
    expect(description?.className).toMatch(/whitespace-pre-wrap/);
    expect(container.querySelector('b')).toBeNull();
    expect(container.querySelector('img')).toBeNull();
  });
});
