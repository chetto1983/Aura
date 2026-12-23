import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import '../../i18n/i18n';
import { ApprovalAnswers } from '../ApprovalAnswers';
import type { ApprovalAnswer } from '../useApprovalAnswer';
import type { Approval } from '../useApprovals';
import { approval, renderCard, stubResolve, type ResolveCall } from './approvalCardHarness';

// A gateway approval (spec 2026-12-22): one click approves once, the longer scopes are in a menu.

const mailScope = (scope: string) => ({
  label: `Approve ${scope}`,
  value: `gateway_scope:${scope}:mail__send_message`,
});

function mailApproval(over: Partial<Approval> = {}, params: Record<string, string> = {}): Approval {
  return approval({
    token: 't-mail',
    conversation_id: 'c-1',
    kind: 'approval',
    question: 'Approve mail__send_message?',
    title: 'Send a message',
    options: ['once', 'session', 'always'].map(mailScope),
    presentation: {
      key: 'approval.gateway.mutation',
      params: { tool: 'mail__send_message', risk: 'destructive', args: 'to: a@x.test', ...params },
    },
    ...over,
  });
}

const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name });

describe('InlineApprovalCard with gateway scopes', () => {
  let calls: ResolveCall[];
  beforeEach(() => {
    calls = [];
    vi.stubGlobal('fetch', stubResolve(calls));
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('one click approves once', async () => {
    renderCard({ approval: mailApproval() });
    fireEvent.click(button('Approve once'));
    await screen.findByText('Answered.');
    expect(calls.map((call) => call.body)).toEqual([
      { action: 'accept', content: 'gateway_scope:once:mail__send_message' },
    ]);
  });

  // The request is not drawn as busy until a tick after the click, so a greyed button is not
  // enough: the second click must find an answer already on its way.
  it('two fast clicks, or an approval then a decline, send one answer', async () => {
    const onResolutionStarted = vi.fn();
    renderCard({ approval: mailApproval(), onResolutionStarted });
    const approve = button('Approve once');
    const decline = button('Decline');
    act(() => {
      approve.click();
      approve.click();
      decline.click();
    });
    await screen.findByText('Answered.');
    expect(calls).toHaveLength(1);
    expect(calls[0]?.body.action).toBe('accept');
    expect(onResolutionStarted).toHaveBeenCalledTimes(1);
  });

  it('the longer scopes are in the menu, naming what they cover', async () => {
    renderCard({ approval: mailApproval() });
    fireEvent.keyDown(button('Other durations'), { key: 'Enter' });
    expect(screen.getAllByRole('menuitem').map((item) => item.textContent)).toEqual([
      'Approve mail__send_message for this conversation',
      'Always approve mail__send_message, tasks included',
    ]);
    expect(calls).toHaveLength(0);
    fireEvent.click(screen.getByRole('menuitem', { name: /^Always approve/ }));
    await screen.findByText('Answered.');
    expect(screen.getByText('Always approve mail__send_message, tasks included')).toBeTruthy();
    expect(calls.map((call) => call.body)).toEqual([
      { action: 'accept', content: 'gateway_scope:always:mail__send_message' },
    ]);
  });

  it('a card offering only once has no menu', () => {
    renderCard({ approval: mailApproval({ options: [mailScope('once')] }) });
    expect(button('Approve once')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Other durations' })).toBeNull();
  });

  it('scopes without once stay rows: no button promises what the server did not offer', () => {
    renderCard({ approval: mailApproval({ options: [mailScope('session')] }) });
    expect(screen.queryByRole('button', { name: /^Approve/ })).toBeNull();
    expect(screen.getByRole('option', { name: /for this conversation/ })).toBeTruthy();
    expect(button('Answer').disabled).toBe(true);
  });

  it('shows the title, the code name under it, and none of the machine words', () => {
    renderCard({ approval: mailApproval() });
    const card = screen.getByRole('form', { name: 'Send a message' });
    expect(screen.getByRole('heading', { name: 'Send a message' })).toBeTruthy();
    expect(screen.getByText('mail__send_message')).toBeTruthy();
    expect(card.textContent).not.toMatch(/WITHHELD|risk=|Review the scope|args:/);
  });

  it.each(['', 'mail__send_message'])('with the title %j the code name alone heads it', (title) => {
    renderCard({ approval: mailApproval({ title }) });
    expect(screen.getByRole('heading').textContent).toBe('mail__send_message');
    expect(screen.getAllByText('mail__send_message')).toHaveLength(1);
  });

  it('keeps the target and what was left out under the values', () => {
    renderCard({
      approval: mailApproval({}, { omitted: '3', omitted_args: '1', target: 'Posta' }),
    });
    const tail = screen.getByText(/3 more characters not shown/);
    expect(tail.textContent).toMatch(/1 more argument not shown[^]*target: Posta/);
    expect(
      screen.getByTestId('approval-args').compareDocumentPosition(tail) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it.each([
    [500, "Couldn't resume this run. It may have already been answered or cancelled."],
    [409, 'Conversation busy: try again in a moment.'],
  ])('a click refused with %i says why, and the next one goes out', async (code, text) => {
    const answered = stubResolve(calls);
    let refused = false;
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if (refused) return answered(input, init);
        refused = true;
        return Promise.resolve(new Response('refused', { status: code }));
      }),
    );
    renderCard({ approval: mailApproval() });
    fireEvent.click(button('Approve once'));
    expect((await screen.findByRole('status')).textContent).toBe(text);
    fireEvent.click(button('Approve once'));
    await screen.findByText('Answered.');
    expect(screen.queryByText(text)).toBeNull();
    expect(calls).toHaveLength(1);
  });

  it('while an answer is on its way, no other can be given, from the open menu included', async () => {
    let settle: (response: Response) => void = () => undefined;
    const pending = vi.fn(
      () =>
        new Promise<Response>((resolve) => {
          settle = resolve;
        }),
    );
    vi.stubGlobal('fetch', pending);
    renderCard({ approval: mailApproval() });
    const approve = button('Approve once');
    const more = button('Other durations');
    act(() => {
      approve.click();
    });
    fireEvent.keyDown(more, { key: 'Enter' });
    await waitFor(() => {
      expect(approve.disabled).toBe(true);
    });
    expect(more.disabled).toBe(true);
    const items = screen.getAllByRole('menuitem');
    expect(items).toHaveLength(2);
    for (const item of items) {
      expect(item.getAttribute('aria-disabled')).toBe('true');
      fireEvent.click(item);
    }
    expect(pending).toHaveBeenCalledTimes(1);
    act(() => {
      settle(new Response('refused', { status: 500 }));
    });
    await waitFor(() => {
      expect(approve.disabled).toBe(false);
    });
  });

  it('Cancel run is in the top corner, before the values, and asks first while streaming', async () => {
    renderCard({ approval: mailApproval(), isStreaming: true });
    const cancel = button('Cancel run');
    expect(
      cancel.compareDocumentPosition(screen.getByTestId('approval-args')) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    fireEvent.click(cancel);
    expect(calls).toHaveLength(0);
    fireEvent.click(button('Stop run'));
    await screen.findByText('Run cancelled.');
    expect(calls.map((call) => call.body)).toEqual([{ action: 'cancel' }]);
  });

  // Ruling T12-C4: a tool's own card (a destructive shell command) carries one option, once, so
  // it is a button and never a free reply an empty answer could accept.
  it('a tool-sourced shell card is a once button under its whole text, with no text field', async () => {
    renderCard({
      approval: approval({
        token: 't-shell',
        conversation_id: 'c-1',
        kind: 'approval',
        question: 'Approve shell_exec command?',
        options: [{ label: 'Approve once', value: 'gateway_scope:once:shell_exec' }],
        presentation: {
          key: 'approval.shell.command',
          params: { cwd: '/workspace/proj', command: 'rm -rf build', digest: 'ab12' },
        },
      }),
    });
    expect(screen.queryByRole('textbox')).toBeNull();
    const card = screen.getByRole('form', { name: 'Shell command' });
    for (const line of ['/workspace/proj', 'rm -rf build', 'sha256: ab12']) {
      expect(card.textContent).toContain(line);
    }
    fireEvent.click(button('Approve once'));
    await waitFor(() => {
      expect(calls).toHaveLength(1);
    });
    expect(calls[0]?.body).toEqual({ action: 'accept', content: 'gateway_scope:once:shell_exec' });
  });

  it('a gateway approval graded destructive draws the destructive variant', () => {
    renderCard({ approval: mailApproval() });
    expect(screen.getByRole('form').getAttribute('data-variant')).toBe('destructive');
    expect(screen.getByRole('img', { name: 'Destructive action' })).toBeTruthy();
    expect(button('Approve once').className).toContain('bg-destructive');
  });

  it.each([
    ['a scope', mailApproval()],
    ['a reply', mailApproval({ options: [] })],
    ['a choice', mailApproval({ options: ['Yes', 'No'] })],
  ])('an answer not armed is disabled and sends nothing: %s', (_, request) => {
    const submit = vi.fn();
    const answer: ApprovalAnswer = {
      submit,
      busy: false,
      error: null,
      dismissError: vi.fn(),
      outcome: undefined,
      given: '',
      sent: undefined,
    };
    render(<ApprovalAnswers approval={request} answer={answer} armed={false} />);
    const controls = screen
      .getAllByRole<HTMLButtonElement>('button')
      .concat(screen.queryAllByRole<HTMLButtonElement>('option'))
      .concat(screen.queryAllByRole<HTMLButtonElement>('textbox'));
    expect(controls.length).toBeGreaterThan(2);
    for (const control of controls) {
      expect(control.disabled).toBe(true);
      fireEvent.click(control);
      fireEvent.keyDown(control, { key: 'Enter' });
    }
    // jsdom gives a disabled trigger the key a browser would not.
    for (const item of screen.queryAllByRole('menuitem')) {
      expect(item.getAttribute('aria-disabled')).toBe('true');
      fireEvent.click(item);
    }
    expect(submit).not.toHaveBeenCalled();
  });
});
