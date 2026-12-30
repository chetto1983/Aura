import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import type { Approval } from '../../approvals/useApprovals';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { approvalsFetch, first, historyResponse, renderChat, row } from './approvalChatHarness';

beforeEach(async () => {
  await i18n.changeLanguage('en');
  localStorage.removeItem('aura.chat.reasoning.shown');
  vi.stubGlobal('CSS', { escape: (value: string) => value });
});

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.removeItem('aura.chat.reasoning.shown');
});

describe('ExternalStoreChat approval gate', () => {
  it.each([
    [
      'en',
      'Approval required',
      'Expired — auto-resolved.',
      'Answer the request above to continue.',
    ],
    [
      'it',
      'Approvazione richiesta',
      'Scaduta — risolta automaticamente.',
      'Rispondi alla richiesta qui sopra per continuare.',
    ],
  ] as const)(
    'renders the exact %s approval frame, terminal state, and accessible lock copy',
    async (language, frame, terminal, lock) => {
      await i18n.changeLanguage(language);
      const terminalRow: Approval = {
        ...row('expired', 'Old approval'),
        kind: 'approval',
        terminal: true,
      };
      const pendingRow: Approval = {
        ...row('pending', 'Current approval'),
        kind: 'approval',
        options: [{ label: 'Approve once', value: 'gateway_scope:once:board' }],
      };
      vi.stubGlobal('fetch', approvalsFetch([terminalRow, pendingRow], []));
      renderChat(<ExternalStoreChat threadId="c-1" />);

      expect(await screen.findAllByText(frame)).toHaveLength(2);
      expect(screen.getByText(terminal).textContent).toBe(terminal);
      const composer = await screen.findByTestId('chat-composer');
      const hintId = composer.getAttribute('aria-describedby');
      expect(composer.getAttribute('aria-disabled')).toBe('true');
      expect(hintId).not.toBeNull();
      expect(document.getElementById(hintId ?? '')?.textContent).toBe(lock);
    },
  );

  it('draws the cards inside the thread scroll, not between it and the composer', async () => {
    vi.stubGlobal('fetch', approvalsFetch([row('token-1', 'First decision')], []));
    renderChat(<ExternalStoreChat threadId="c-1" />);

    const cards = await screen.findByTestId('thread-approvals');
    const composer = await screen.findByTestId('chat-composer');
    const viewport = cards.parentElement?.closest('.overflow-y-auto');
    expect(viewport).not.toBeNull();
    expect(viewport?.contains(composer)).toBe(false);
    expect(composer.getAttribute('aria-disabled')).toBe('true');
  });

  it('renders ordered approvals before a locked composer and re-drives exactly once after the third answer', async () => {
    const pending = [
      row('token-1', 'First decision'),
      row('token-2', 'Second decision'),
      row('token-3', 'Third decision'),
    ];
    const runRequests: RequestInit[] = [];
    vi.stubGlobal('fetch', approvalsFetch(pending, runRequests));
    renderChat(<ExternalStoreChat threadId="c-1" />);

    const composer = await screen.findByTestId('chat-composer');
    const cards = await screen.findByTestId('thread-approvals');
    expect(cards.compareDocumentPosition(composer) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(composer.getAttribute('aria-disabled')).toBe('true');
    expect(screen.getByPlaceholderText('Ask Aura')).toHaveProperty('disabled', true);
    expect(screen.getByRole('button', { name: 'Add files' })).toHaveProperty('disabled', true);

    fireEvent.click(first(screen.getAllByRole('option', { name: 'Yes' })));
    fireEvent.click(first(screen.getAllByRole('button', { name: 'Answer' })));
    await waitFor(() => {
      expect(runRequests).toHaveLength(0);
    });
    await waitFor(() => {
      expect(
        document.activeElement
          ?.closest('[data-approval-token]')
          ?.getAttribute('data-approval-token'),
      ).toBe('token-2');
    });

    fireEvent.click(first(screen.getAllByRole('option', { name: 'Yes' })));
    fireEvent.click(first(screen.getAllByRole('button', { name: 'Answer' })));
    await waitFor(() => {
      expect(runRequests).toHaveLength(0);
    });
    await waitFor(() => {
      expect(
        document.activeElement
          ?.closest('[data-approval-token]')
          ?.getAttribute('data-approval-token'),
      ).toBe('token-3');
    });
    fireEvent.click(first(screen.getAllByRole('option', { name: 'Yes' })));
    fireEvent.click(first(screen.getAllByRole('button', { name: 'Answer' })));
    await waitFor(() => {
      expect(runRequests).toHaveLength(1);
    });
    expect(screen.getByPlaceholderText('Ask Aura')).toHaveProperty('disabled', false);
    await waitFor(() => {
      expect(document.activeElement).toBe(screen.getByPlaceholderText('Ask Aura'));
    });
  });

  it.each([
    ['shows the reply of a run that already went on', false],
    ['keeps the thread as it is when the history cannot be read', true],
  ])('%s, with no error and no empty turn', async (_name, unreadable) => {
    const asked = { id: 'u1', role: 'user', content: 'Send it' };
    const replied = { id: 'a1', role: 'assistant', content: 'Sent from the server.' };
    const runRequests: RequestInit[] = [];
    const base = approvalsFetch([row('token-1', 'First decision')], runRequests, [
      asked,
    ]) as unknown as typeof fetch;
    const server = vi.fn((input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
      if (input === '/agent/run') {
        runRequests.push(init ?? {});
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      if (input === '/threads/c-1/messages?from=1' && runRequests.length > 0) {
        return Promise.resolve(
          unreadable ? new Response(null, { status: 500 }) : historyResponse([asked, replied]),
        );
      }
      return base(input, init);
    });
    vi.stubGlobal('fetch', server);
    renderChat(<ExternalStoreChat threadId="c-1" />);

    fireEvent.click(await screen.findByRole('option', { name: 'Yes' }));
    fireEvent.click(screen.getByRole('button', { name: 'Answer' }));
    await waitFor(() => {
      expect(runRequests).toHaveLength(1);
      expect(screen.getByPlaceholderText('Ask Aura')).toHaveProperty('disabled', false);
      expect(screen.queryByRole('button', { name: 'Stop the current response' })).toBeNull();
    });
    if (!unreadable) expect(await screen.findByText('Sent from the server.')).toBeInTheDocument();
    expect(screen.getByText('Send it')).toBeInTheDocument();
    expect(document.querySelectorAll('[data-message-role="assistant"]')).toHaveLength(
      unreadable ? 0 : 1,
    );
    expect(document.body.textContent).not.toMatch(/HTTP 204|went wrong|error/i);
  });

  it('cancels the approval queue without re-driving and restores composer focus', async () => {
    const runRequests: RequestInit[] = [];
    vi.stubGlobal(
      'fetch',
      approvalsFetch(
        [row('token-1', 'First decision'), row('token-2', 'Second decision')],
        runRequests,
      ),
    );
    renderChat(<ExternalStoreChat threadId="c-1" />);

    const composer = await screen.findByTestId('chat-composer');
    expect(composer.getAttribute('aria-disabled')).toBe('true');
    const cancelButtons = await screen.findAllByRole('button', { name: 'Cancel run' });
    fireEvent.click(first(cancelButtons));

    await waitFor(() => {
      expect(screen.getByPlaceholderText('Ask Aura')).toHaveProperty('disabled', false);
    });
    expect(runRequests).toHaveLength(0);
    await waitFor(() => {
      expect(document.activeElement).toBe(screen.getByPlaceholderText('Ask Aura'));
    });
  });

  it('escapes special approval tokens before focusing the next card', async () => {
    const nextToken = 'next"quoted/slash';
    const escape = vi.fn((value: string) => value.replaceAll('"', '\\"'));
    vi.stubGlobal('CSS', { escape });
    vi.stubGlobal(
      'fetch',
      approvalsFetch([row('first', 'First decision'), row(nextToken, 'Second decision')], []),
    );
    renderChat(<ExternalStoreChat threadId="c-1" />);

    fireEvent.click(first(await screen.findAllByRole('option', { name: 'Yes' })));
    fireEvent.click(first(screen.getAllByRole('button', { name: 'Answer' })));

    await waitFor(() => {
      expect(
        document.activeElement
          ?.closest('[data-approval-token]')
          ?.getAttribute('data-approval-token'),
      ).toBe(nextToken);
    });
    expect(escape).toHaveBeenCalledWith(nextToken);
  });

  it('focuses special approval tokens through the dataset fallback when CSS.escape is absent', async () => {
    const nextToken = 'next "quoted"/slash';
    vi.stubGlobal('CSS', undefined);
    vi.stubGlobal(
      'fetch',
      approvalsFetch([row('first', 'First decision'), row(nextToken, 'Second decision')], []),
    );
    renderChat(<ExternalStoreChat threadId="c-1" />);

    fireEvent.click(first(await screen.findAllByRole('option', { name: 'Yes' })));
    fireEvent.click(first(screen.getAllByRole('button', { name: 'Answer' })));

    await waitFor(() => {
      expect(
        document.activeElement
          ?.closest('[data-approval-token]')
          ?.getAttribute('data-approval-token'),
      ).toBe(nextToken);
    });
  });

  // Spec "Cards on every surface": a parked call's card renders its stored presentation, every
  // key in both languages, and the composer stays locked while it is pending.
  it.each([
    [
      'en',
      [
        'Skill management',
        'Shell command',
        'Approve plugin install?',
        'Approve plugin removal?',
        'Approve cancelling a task not scheduled in this chat?',
      ],
    ],
    [
      'it',
      [
        'Gestione delle competenze',
        'Comando nella shell',
        "Approva l'installazione del plugin?",
        'Approva la rimozione del plugin?',
        "Approva l'annullamento di un'attività non pianificata in questa chat?",
      ],
    ],
  ] as const)(
    'renders every tool approval key in %s and locks the composer',
    async (language, lines) => {
      await i18n.changeLanguage(language);
      const parked = (key: string, params: Record<string, string>, call: string): Approval => ({
        ...row(`park-${call}`, 'Approve this call?'),
        kind: 'approval',
        options: [],
        priority: 80,
        presentation: { key, params },
        tool_call_id: call,
      });
      const plugin = {
        plugin: 'broker',
        source: 'github.com/acme/broker@1f2e',
        skills: '(1): analyze',
        connectors: '(0): none',
        digest: 'cd34',
      };
      vi.stubGlobal(
        'fetch',
        approvalsFetch(
          [
            parked(
              'approval.gateway.mutation',
              { tool: 'skill_manage', risk: 'destructive', args: 'action, name' },
              'g',
            ),
            parked(
              'approval.shell.command',
              { cwd: '/workspace', command: 'rm -rf build', digest: 'ab12' },
              's',
            ),
            parked(
              'approval.plugin.install',
              { ...plugin, skipped: '(0): none', mcp: 'enabled', notes: '(0): none' },
              'pi',
            ),
            parked('approval.plugin.remove', { ...plugin, data: 'kept' }, 'pr'),
            parked(
              'approval.task.cancel',
              {
                task: 'report',
                kind: 'agent_job',
                schedule: 'every day 07:00',
                next: 'none',
                payload: 'send the report',
                digest: 'aa77',
              },
              't',
            ),
          ],
          [],
        ),
      );
      renderChat(<ExternalStoreChat threadId="c-1" />);

      const cards = await screen.findByTestId('thread-approvals');
      // The five share a card: each shows what it approves once its line is open.
      const rows = await within(cards).findAllByRole('listitem');
      expect(rows).toHaveLength(lines.length);
      for (const [index, line] of lines.entries()) {
        const item = first(rows.slice(index));
        const toggle = first(within(item).getAllByRole('button'));
        if (toggle.getAttribute('aria-expanded') === 'false') fireEvent.click(toggle);
        expect(item.textContent).toContain(line);
        expect(item.textContent).not.toContain('Approve this call?');
      }
      const composer = await screen.findByTestId('chat-composer');
      expect(composer.getAttribute('aria-disabled')).toBe('true');
    },
  );

  // The operator's rejection is a refusal too (spec 2026-10-12): a decline marks the call the
  // tool approval parked Refused at once, before any reload, and it stops waiting. An accept
  // leaves its call as it was.
  it('a decline marks the parked call Refused at once, and an accept does not', async () => {
    const parkedCall = (id: string) => ({
      id,
      type: 'function',
      function: { name: 'board', arguments: `{"action":"delete","id":"${id}"}` },
      awaitingInput: true,
    });
    const approval = (token: string, call: string): Approval => ({
      ...row(token, `Approve board (risk=destructive)? ${call}`),
      kind: 'approval',
      tool_call_id: call,
    });
    const history = [
      { id: 'msg-0', role: 'user', content: 'delete both cards' },
      { id: 'msg-1', role: 'assistant', toolCalls: [parkedCall('a'), parkedCall('b')] },
    ];
    vi.stubGlobal(
      'fetch',
      approvalsFetch([approval('gate-a', 'a'), approval('gate-b', 'b')], [], history),
    );
    renderChat(<ExternalStoreChat threadId="c-1" />);

    // Each line takes an answer 600 ms after it opened by itself.
    const enabled = async (role: string, name: string) => {
      await waitFor(() => {
        expect(screen.getByRole<HTMLButtonElement>(role, { name }).disabled).toBe(false);
      });
      return screen.getByRole(role, { name });
    };
    fireEvent.click(await enabled('option', 'Yes'));
    fireEvent.click(await enabled('button', 'Answer'));
    await screen.findByText('1 of 2');
    fireEvent.click(await enabled('button', 'Decline'));

    // Each row: how many times it says Refused.
    await waitFor(() => {
      expect(
        screen.getAllByTestId('tool-row').map((r) => within(r).queryAllByText('Refused').length),
      ).toEqual([0, 1]);
    });
  });
});
