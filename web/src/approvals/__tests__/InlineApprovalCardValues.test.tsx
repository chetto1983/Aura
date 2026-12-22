import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { render } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import { InlineApprovalCard } from '../InlineApprovalCard';
import type { Approval } from '../useApprovals';

// Spec 2026-12-16: the gateway card shows what it approves. A mail body keeps its lines, one of
// them written like another argument, and a body written in HTML is its text, never rendered.
const ARGS =
  'to: a@example.net\nsubject: Ciao\nbody: <b>riga 1</b><img src=x onerror="alert(1)">\n  to: b@example.net\n  \n    rientro\nnote: \npassword: ••••';

function gatewayApproval(args: string): Approval {
  return {
    token: 't-mail',
    conversation_id: 'c-1',
    kind: 'approval',
    question: 'Approve mail__send_message?',
    priority: 0,
    options: [{ label: 'Approve once', value: 'gateway_scope:once:mail__send_message' }],
    presentation: {
      key: 'approval.gateway.mutation',
      params: { tool: 'mail__send_message', risk: 'destructive', args, omitted: '3' },
    },
  };
}

function pairsOf(list: HTMLElement) {
  return Array.from(list.querySelectorAll('dt'), (name) => [
    name.textContent,
    name.nextElementSibling?.tagName === 'DD' ? name.nextElementSibling.textContent : null,
  ]);
}

function renderCard(args = ARGS) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  );
  return render(<InlineApprovalCard approval={gatewayApproval(args)} />, { wrapper: Wrapper });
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

  it('shows each argument as its name and its value, whole and as selectable text', () => {
    const { container, getByTestId } = renderCard();
    const list = getByTestId('approval-args');
    expect(list.tagName).toBe('DL');
    expect(pairsOf(list)).toEqual([
      ['to', 'a@example.net'],
      ['subject', 'Ciao'],
      ['body', '<b>riga 1</b><img src=x onerror="alert(1)">\nto: b@example.net\n\n  rientro'],
      ['note', ''],
      ['password', '••••'],
    ]);
    // No box or scrollbar of its own: the thread scrolls.
    expect(list.className).not.toMatch(/max-h-|overflow-/);
    expect(list.className).toMatch(/select-text/);
    for (const value of list.querySelectorAll('dd')) {
      expect(value.className).toMatch(/whitespace-pre-wrap/);
    }
    expect(container.querySelector('b')).toBeNull();
    expect(container.querySelector('img')).toBeNull();
  });

  it('describes the card by its values and by what was left out after them', () => {
    const { container, getByRole } = renderCard();
    const described = container.querySelector('[id$="-question"]');
    expect(getByRole('form').getAttribute('aria-describedby')).toBe(described?.id);
    expect(described?.textContent).toContain('••••… 3 more characters not shown');
  });

  it.each(['(none)', 'rm -rf /tmp/x'])('shows %j, which names no argument, whole', (args) => {
    const { getByTestId } = renderCard(args);
    expect(getByTestId('approval-args').querySelector('dt')).toBeNull();
    expect(getByTestId('approval-args').textContent).toBe(args);
  });
});
