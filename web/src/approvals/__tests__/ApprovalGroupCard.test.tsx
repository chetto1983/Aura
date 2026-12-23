import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { StrictMode, type ComponentProps } from 'react';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import '../../i18n/i18n';
import { LEAD_CARD_ATTRIBUTE } from '../../chat/useHeldCard';
import type { Approval } from '../useApprovals';
import type { ApprovalResolution } from '../useThreadApprovals';
import { approval, withClient } from './approvalCardHarness';
import { ThreadCards } from './ThreadCards';

// Several approvals of one turn share a card and are decided one at a time (spec 2026-12-22). The
// server here answers after `delay` ms, and the clock is the test's.

const TOOL = 'mail__send_message';
const CALLS = ['c1', 'c2', 'c3'];

const mail = (token: string, to: string, call: string): Approval =>
  approval({
    token,
    conversation_id: 'conv',
    kind: 'approval',
    question: `Approve ${TOOL}?`,
    title: 'Send a message',
    recipients: to,
    tool_call_id: call,
    options: ['once', 'session'].map((scope) => ({
      label: scope,
      value: `gateway_scope:${scope}:${TOOL}`,
    })),
    presentation: {
      key: 'approval.gateway.mutation',
      params: { tool: TOOL, risk: 'destructive', args: `to: ${to}\nbody: for ${token}` },
    },
  });
const anna = mail('anna', 'anna@x.test', 'c1');
const bruno = mail('bruno', 'bruno@x.test', 'c2');
const carla = mail('carla', 'carla@x.test', 'c3');

const server = { delay: 5, status: 200, outcome: 'pending' };
let posts: string[] = [];

beforeEach(() => {
  vi.useFakeTimers();
  Object.assign(server, { delay: 5, status: 200, outcome: 'pending' });
  posts = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: string, init?: RequestInit) => {
      const { status, outcome, delay } = server;
      const { action } = JSON.parse(init?.body as string) as { action: string };
      posts.push(`${action} ${input.split('/').at(-2) ?? ''}`);
      await new Promise((resolve) => setTimeout(resolve, delay));
      return new Response(JSON.stringify({ outcome, remaining: 1 }), { status });
    }),
  );
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function pass(ms: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

type Lifecycle = Partial<ComponentProps<typeof ThreadCards>>;

function show(rows: readonly Approval[], lifecycle: Lifecycle = {}) {
  const ui = (next: readonly Approval[]) => (
    <ThreadCards threadId="conv" approvals={next} callIds={CALLS} {...lifecycle} />
  );
  // One client for every render, as in the app.
  const shell = withClient(ui(rows));
  const { rerender } = render(shell);
  return (next: readonly Approval[]) => {
    rerender({ ...shell, props: { ...(shell.props as object), children: ui(next) } });
  };
}

const button = (name: string | RegExp) => screen.getByRole<HTMLButtonElement>('button', { name });
const approve = () => screen.queryByRole<HTMLButtonElement>('button', { name: 'Approve once' });
/** The pointer stays where it is: it clicks whatever Approve is drawn there now, if any. */
async function clickApprove() {
  act(() => approve()?.click());
  await pass(0);
}
const lineOf = (to: string) => button(new RegExp(`Send a message ?${to}`));
const card = () => screen.getByRole('form');
const openToken = () =>
  document.querySelector('[data-approval-token]')?.getAttribute('data-approval-token');

describe('ApprovalGroupCard', () => {
  it('one approval draws the single card, two draw one card with two lines', () => {
    const list = show([anna]);
    expect(screen.getByRole('form', { name: 'Send a message' })).toBeTruthy();
    expect(screen.queryByRole('listitem')).toBeNull();
    expect(screen.queryByRole('button', { expanded: true })).toBeNull();

    list([bruno, anna]);
    expect(screen.getByRole('form', { name: '2 requests to approve' })).toBeTruthy();
    expect(screen.getByText('0 of 2')).toBeTruthy();
    expect(screen.getAllByRole('listitem')).toHaveLength(2);
    expect(lineOf('anna@x.test').getAttribute('aria-expanded')).toBe('true');
    expect(lineOf('bruno@x.test').getAttribute('aria-expanded')).toBe('false');
    expect(screen.getByText('for anna')).toBeTruthy();
    expect(screen.queryByText('for bruno')).toBeNull();
    // Two servers' "Send a message" are told apart by the code name.
    expect(screen.getByText(TOOL)).toBeTruthy();
  });

  it('the open line, and it alone, is the one focus and the scroll look for', () => {
    show([anna, bruno]);
    const [first, second] = screen.getAllByRole('listitem');
    expect(first?.getAttribute('data-approval-token')).toBe('anna');
    expect(first?.hasAttribute(LEAD_CARD_ATTRIBUTE)).toBe(true);
    expect(second?.hasAttribute('data-approval-token')).toBe(false);
    expect(second?.hasAttribute(LEAD_CARD_ATTRIBUTE)).toBe(false);
    expect(card().hasAttribute('data-approval-token')).toBe(false);
  });

  it.each([
    { gap: 0, delay: 5 },
    { gap: 80, delay: 5 },
    { gap: 200, delay: 5 },
    { gap: 0, delay: 2000 },
    { gap: 80, delay: 2000 },
    { gap: 200, delay: 2000 },
  ])('a double click decides one call: $gap ms apart, answered in $delay ms', async (timing) => {
    server.delay = timing.delay;
    show([anna, bruno]);
    await pass(600);
    await clickApprove();
    if (timing.gap > 0) await pass(timing.gap);
    await clickApprove();
    expect(posts).toEqual(['accept anna']);

    await pass(timing.delay);
    expect(openToken()).toBe('bruno');
    await clickApprove();
    expect(posts).toHaveLength(1);
    await pass(600);
    expect(approve()?.disabled).toBe(false);
    await clickApprove();
    expect(posts).toEqual(['accept anna', 'accept bruno']);
  });

  it.each([false, true])('the pause lasts 600 ms, StrictMode %s', async (strict) => {
    const ui = withClient(<ThreadCards threadId="conv" approvals={[anna]} callIds={CALLS} />);
    render(strict ? <StrictMode>{ui}</StrictMode> : ui);
    for (const name of ['Approve once', 'Decline', 'Other durations', 'Cancel run']) {
      expect(button(name).disabled, name).toBe(true);
    }
    await pass(599);
    expect(approve()?.disabled).toBe(true);
    await pass(1);
    expect(approve()?.disabled).toBe(false);
  });

  // Rows may arrive one poll apart, and the next card's Approve lands where the last one was.
  it('the pause covers a card that arrives alone, right after another was decided', async () => {
    const list = show([anna]);
    await pass(600);
    await clickApprove();
    await pass(5);
    expect(screen.getAllByText('Answered.').length).toBeGreaterThan(0);
    await pass(100);
    list([bruno]);
    expect(screen.queryByRole('listitem')).toBeNull();
    await clickApprove();
    await pass(500);
    await clickApprove();
    expect(posts).toEqual(['accept anna']);
    await pass(100);
    await clickApprove();
    expect(posts).toEqual(['accept anna', 'accept bruno']);
  });

  it('an approval that joins while the first is being answered remounts nothing', async () => {
    server.delay = 2000;
    const onResolved = vi.fn<(resolution: ApprovalResolution) => void>();
    const list = show([bruno], { onResolved });
    await pass(600);
    const values = screen.getByTestId('approval-args');
    await clickApprove();
    await pass(100);
    // It goes before the first, so the first also changes place.
    list([bruno, anna]);
    expect(screen.getAllByRole('listitem')).toHaveLength(2);
    expect(screen.getByTestId('approval-args')).toBe(values);
    expect(approve()?.disabled).toBe(true);
    await clickApprove();
    await pass(2000);
    expect(posts).toEqual(['accept bruno']);
    expect(onResolved.mock.calls.map(([resolution]) => resolution.approval.token)).toEqual([
      'bruno',
    ]);
    expect(within(lineOf('bruno@x.test')).getByText('Approved')).toBeTruthy();
    expect(openToken()).toBe('anna');
  });

  it('a reply half written survives another approval joining', () => {
    const plain = approval({
      token: 'plain',
      conversation_id: 'conv',
      kind: 'approval',
      tool_call_id: 'c1',
    });
    const list = show([plain]);
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'half a rep' } });
    list([plain, bruno]);
    expect(screen.getByRole<HTMLTextAreaElement>('textbox').value).toBe('half a rep');
  });

  it('a decision marks its line, counts it, and focus goes to the next line’s button, not to Approve', async () => {
    const onResolved = vi.fn();
    show([anna, bruno, carla], { onResolved });
    await pass(600);
    act(() => {
      button('Decline').click();
    });
    await pass(5);
    expect(posts).toEqual(['decline anna']);
    expect(onResolved).toHaveBeenCalledTimes(1);
    expect(within(lineOf('anna@x.test')).getByText('Declined')).toBeTruthy();
    expect(screen.getByText('1 of 3')).toBeTruthy();
    expect(openToken()).toBe('bruno');
    expect(document.activeElement).toBe(lineOf('bruno@x.test'));
  });

  // The browser turns a held Enter into a click at each repeat.
  it('a held Enter does not work the line the focus moved to', () => {
    show([anna, bruno]);
    const next = lineOf('bruno@x.test');
    expect(fireEvent.keyDown(next, { key: 'Enter', repeat: true })).toBe(false);
    expect(fireEvent.keyDown(next, { key: 'Enter' })).toBe(true);
    expect(fireEvent.keyDown(next, { key: 'Tab', repeat: true })).toBe(true);
  });

  // Opening it closes the one above, and its answers land where the closed line was clicked.
  it('a line opened by hand takes an answer after its 600 ms', async () => {
    show([anna, bruno]);
    await pass(1000);
    fireEvent.click(lineOf('bruno@x.test'));
    expect(openToken()).toBe('bruno');
    await pass(120);
    await clickApprove();
    await pass(479);
    expect(approve()?.disabled).toBe(true);
    expect(posts).toEqual([]);
    await pass(1);
    await clickApprove();
    expect(posts).toEqual(['accept bruno']);
    // The person opened it: the focus is theirs.
    expect(document.activeElement).toBe(document.body);
  });

  it('a line closed and opened again quickly starts its pause again', async () => {
    show([anna, bruno]);
    await pass(500);
    fireEvent.click(lineOf('anna@x.test'));
    fireEvent.click(lineOf('anna@x.test'));
    await pass(599);
    expect(approve()?.disabled).toBe(true);
    await pass(1);
    expect(approve()?.disabled).toBe(false);
  });

  it('a decided line opens on its values with no answers', async () => {
    show([anna, bruno]);
    await pass(600);
    await clickApprove();
    await pass(5);
    fireEvent.click(lineOf('anna@x.test'));
    expect(screen.getByText('for anna')).toBeTruthy();
    expect(approve()).toBeNull();
    expect(screen.queryByRole('button', { name: 'Decline' })).toBeNull();
    fireEvent.click(lineOf('anna@x.test'));
    expect(screen.queryByText('for anna')).toBeNull();
    expect(openToken()).toBeUndefined();
  });

  it('a failed decision says why on its line, stays open and keeps the others', async () => {
    server.status = 409;
    show([anna, bruno]);
    await pass(600);
    await clickApprove();
    await pass(5);
    const busy = 'Conversation busy: try again in a moment.';
    const [first, second] = screen.getAllByRole('listitem') as [HTMLElement, HTMLElement];
    expect(within(first).getByText(busy)).toBeTruthy();
    expect(openToken()).toBe('anna');
    expect(approve()?.disabled).toBe(false);
    expect(within(second).queryByText(busy)).toBeNull();
    expect(screen.getByText('0 of 2')).toBeTruthy();

    // Closed, or with another line open, it still says so.
    fireEvent.click(lineOf('bruno@x.test'));
    expect(within(first).getByText(busy)).toBeTruthy();
    expect(within(second).queryByText(busy)).toBeNull();
  });

  it('the open call decided from Telegram while its answer goes out: no other line opens', async () => {
    Object.assign(server, { status: 404, delay: 300 });
    const list = show([anna, bruno, carla]);
    await pass(600);
    await clickApprove();
    await pass(100);
    // The poll drops it first: its answer is still on its way, so it keeps its place.
    list([carla, bruno]);
    expect(approve()?.disabled).toBe(true);
    expect(screen.queryByText('No longer waiting')).toBeNull();
    await pass(200);
    expect(within(lineOf('anna@x.test')).getByText('No longer waiting')).toBeTruthy();
    expect(openToken()).toBe('anna');
    expect(screen.getByText('for anna')).toBeTruthy();
    expect(approve()).toBeNull();
    expect(posts).toHaveLength(1);
  });

  it('an answer that got through after a poll dropped its row still counts', async () => {
    server.delay = 300;
    const onResolved = vi.fn();
    const list = show([anna, bruno], { onResolved });
    await pass(600);
    await clickApprove();
    list([bruno]);
    await pass(300);
    expect(onResolved).toHaveBeenCalledTimes(1);
    expect(within(lineOf('anna@x.test')).getByText('Approved')).toBeTruthy();
    expect(openToken()).toBe('bruno');
  });

  // The run resumes from this report: a card gone from the screen must still make it.
  it('the last answer is reported even when a poll took its card away first', async () => {
    server.delay = 300;
    const onResolved = vi.fn();
    const list = show([anna], { onResolved });
    await pass(600);
    await clickApprove();
    list([]);
    expect(screen.queryByRole('form')).toBeNull();
    await pass(300);
    expect(onResolved).toHaveBeenCalledTimes(1);
  });

  it('Cancel run appears once and cancels with the first waiting token', async () => {
    const list = show([anna, bruno, carla]);
    await pass(600);
    await clickApprove();
    await pass(700);
    fireEvent.click(lineOf('carla@x.test'));
    await pass(600);
    server.outcome = 'terminated';
    fireEvent.click(button('Cancel run'));
    await pass(5);
    expect(posts).toEqual(['accept anna', 'cancel bruno']);
    expect(within(card()).getByText('Run cancelled.')).toBeTruthy();
    expect(approve()).toBeNull();
    expect(screen.queryByRole('button', { name: 'Cancel run' })).toBeNull();
    list([]);
    expect(screen.queryByRole('form')).toBeNull();
  });

  // One raised by a background run can be in the first list after the cancel.
  it('an approval that comes right after a cancel can be answered', async () => {
    const list = show([anna, bruno]);
    await pass(600);
    server.outcome = 'terminated';
    fireEvent.click(button('Cancel run'));
    await pass(5);
    list([carla]);
    expect(screen.queryByText('Run cancelled.', { selector: '[data-tone]' })).toBeNull();
    expect(screen.queryByRole('listitem')).toBeNull();
    await pass(600);
    expect(button('Cancel run').disabled).toBe(false);
    await clickApprove();
    expect(posts).toEqual(['cancel anna', 'accept carla']);
  });

  it('a cancel that gets through after a thread switch leaves the other thread’s card alone', async () => {
    server.delay = 300;
    const list = show([anna, bruno]);
    await pass(600);
    fireEvent.click(button('Cancel run'));
    await pass(1);
    list([{ ...carla, conversation_id: 'other' }]);
    await pass(700);
    expect(posts).toEqual(['cancel anna']);
    expect(approve()?.disabled).toBe(false);
  });

  it('while the run is being cancelled nothing can be approved, and a refusal says why', async () => {
    Object.assign(server, { delay: 300, status: 500 });
    show([anna, bruno]);
    await pass(600);
    fireEvent.click(button('Cancel run'));
    await pass(1);
    expect(approve()?.disabled).toBe(true);
    await pass(300);
    expect(approve()?.disabled).toBe(false);
    expect(within(card()).getByText(/Couldn't resume this run/)).toBeTruthy();
    // The next answer clears it: it would read as that answer's own failure.
    server.status = 200;
    await clickApprove();
    await pass(1);
    expect(button('Cancel run').disabled).toBe(true);
    await pass(300);
    expect(screen.queryByText(/Couldn't resume this run/)).toBeNull();
    await pass(600);
    expect(button('Cancel run').disabled).toBe(false);
  });

  it('an ask_user question stays outside the card', () => {
    const question = approval({ token: 'q', conversation_id: 'conv' });
    show([question, anna, bruno]);
    expect(
      screen.getAllByRole('form').map((form) => within(form).getByRole('heading').textContent),
    ).toEqual(['Input required', '2 requests to approve']);
    expect(screen.getAllByRole('listitem')).toHaveLength(2);
  });

  it('another conversation’s approvals replace the card', async () => {
    const list = show([anna, bruno]);
    await pass(600);
    await clickApprove();
    await pass(605);
    list([{ ...carla, conversation_id: 'other' }]);
    expect(screen.queryByRole('listitem')).toBeNull();
    expect(screen.getByText('for carla')).toBeTruthy();
    expect(approve()?.disabled).toBe(true);
  });

  it('says it is destructive when one of its calls is', () => {
    const mild = { ...bruno, presentation: undefined };
    const { presentation: _, ...plain } = mild;
    const list = show([plain, { ...plain, token: 'other' }]);
    expect(screen.queryByRole('img', { name: 'Destructive action' })).toBeNull();
    expect(card().getAttribute('data-variant')).toBe('default');
    list([plain, anna]);
    expect(screen.getByRole('img', { name: 'Destructive action' })).toBeTruthy();
    expect(card().getAttribute('data-variant')).toBe('destructive');
  });
});
