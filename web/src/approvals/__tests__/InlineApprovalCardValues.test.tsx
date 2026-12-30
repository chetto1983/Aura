import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import type { Approval } from '../useApprovals';
import { renderCard as renderRequest } from './approvalCardHarness';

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
  return renderRequest({ approval: gatewayApproval(args) });
}

function renderShell(params: Record<string, string>) {
  return renderRequest({
    approval: {
      ...gatewayApproval(''),
      question: 'The server’s own shell question',
      presentation: { key: 'approval.shell.command', params },
    },
  });
}

describe('InlineApprovalCard values', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('[]', { status: 200 }))),
    );
  });
  afterEach(async () => {
    vi.unstubAllGlobals();
    // Unmount first: a language change re-renders a mounted card outside act.
    cleanup();
    await i18n.changeLanguage('en');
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

  it('draws no list when the target stands for the only argument', () => {
    const card = gatewayApproval('');
    const params = {
      tool: 'crm__delete-company-tool',
      risk: 'destructive',
      args: '',
      target: 'azienda «Rossi»',
    };
    const { container, queryByTestId } = renderRequest({
      approval: { ...card, presentation: { key: 'approval.gateway.mutation', params } },
    });
    expect(queryByTestId('approval-args')).toBeNull();
    expect(container.querySelector('[id$="-question"]')?.textContent).toBe(
      'target: azienda «Rossi»',
    );
  });

  const SHELL = {
    cwd: '/workspace/proj',
    command: 'rm -rf build\ndirectory: /etc\n  sha256: 00',
    digest: 'ab12',
  };

  // The command is the call's own value: a line written like another field stays inside it.
  it('shows a shell command in pairs, whole, with its sha256 and scope under them', () => {
    const { getByTestId, getByRole, container } = renderShell(SHELL);
    expect(pairsOf(getByTestId('approval-args'))).toEqual([
      ['directory', '/workspace/proj'],
      ['command', SHELL.command],
    ]);
    expect(getByRole('heading').textContent).toBe('Shell command');
    expect(getByRole('heading').nextElementSibling?.textContent).toBe('shell_exec');
    expect(container.querySelector('dl + p')?.textContent).toBe(
      'sha256: ab12\nApproving covers this command text in this directory, and whatever that text points to when it runs.',
    );
  });

  it.each([
    [{ env: 'A, B' }, ["variabili d'ambiente", 'A, B']],
    [{ background: 'true' }, ['in background', 'sì']],
    [{ timeout_ms: '60000' }, ['timeout_ms', '60000']],
  ])('shows the shell option %j only when it is set', async (option, pair) => {
    await i18n.changeLanguage('it');
    const { getByTestId } = renderShell({ ...SHELL, ...option });
    const pairs = pairsOf(getByTestId('approval-args'));
    expect(pairs.map(([name]) => name)).toEqual(['cartella', 'comando', pair[0]]);
    expect(pairs[2]).toEqual(pair);
  });

  it.each(['cwd', 'command', 'digest'])('without %s a shell card is the server question', (key) => {
    const params = Object.fromEntries(Object.entries(SHELL).filter(([name]) => name !== key));
    const { getByText, queryByTestId } = renderShell(params);
    expect(queryByTestId('approval-args')).toBeNull();
    expect(getByText('The server’s own shell question')).toBeTruthy();
  });
});
