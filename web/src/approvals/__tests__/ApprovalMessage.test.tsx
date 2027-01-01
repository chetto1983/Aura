import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import type { Approval } from '../useApprovals';
import {
  approval,
  renderCard,
  stubResolve,
  withClient,
  type ResolveCall,
} from './approvalCardHarness';
import { ThreadCards } from './ThreadCards';

// A message that leaves is approved or not sent (spec 2026-12-22 "edit before sending"); every other
// approval keeps its words, in the same card too.

function gated(token: string, tool: string, over: Partial<Approval> = {}): Approval {
  return approval({
    token,
    conversation_id: 'conv',
    kind: 'approval',
    question: `Approve ${tool}?`,
    tool_call_id: token,
    options: ['once', 'session', 'always'].map((scope) => ({
      label: scope,
      value: `gateway_scope:${scope}:${tool}`,
    })),
    presentation: {
      key: 'approval.gateway.mutation',
      params: { tool, risk: 'destructive', args: `body: for ${token}` },
    },
    ...over,
  });
}

const mail = (token: string, subject: string): Approval =>
  gated(token, 'mail__send_message', {
    title: 'Send a message',
    recipients: 'anna@x.test',
    message: { fields: ['subject', 'body'], subject },
  });
const deletion = gated('deletion', 'mail__delete_event', {
  title: 'Delete an event',
  recipients: 'anna@x.test',
});

const button = (name: string | RegExp) => screen.getByRole<HTMLButtonElement>('button', { name });
const items = () => screen.getAllByRole('listitem');
const held = () => i18n.t('approval.message.held');
const spoken = () => screen.getByTestId('thread-approvals').lastElementChild?.textContent;

describe('an approval that is a message', () => {
  let calls: ResolveCall[];
  beforeEach(() => {
    calls = [];
    vi.stubGlobal('fetch', stubResolve(calls));
  });
  afterEach(async () => {
    cleanup();
    vi.useRealTimers();
    vi.unstubAllGlobals();
    await i18n.changeLanguage('en');
  });

  async function pass(ms: number) {
    await act(async () => {
      await vi.advanceTimersByTimeAsync(ms);
    });
  }

  /** Shows the rows past the pause of the card that opened, on the test's clock. */
  async function show(...rows: readonly Approval[]) {
    vi.useFakeTimers();
    render(withClient(<ThreadCards approvals={rows} callIds={rows.map((row) => row.token)} />));
    await pass(600);
  }

  async function press(name: string) {
    act(() => {
      button(name).click();
    });
    await pass(600);
  }

  it.each([
    ['en', 'Send', "Don't send", 'Approved', 'Not sent'],
    ['it', 'Invia', 'Non inviare', 'Approvata', 'Non inviata'],
  ])(
    'alone, in %s: its answers and how it ended',
    async (language, send, decline, approved, not) => {
      await i18n.changeLanguage(language);
      const { unmount } = renderCard({ approval: mail('m1', 'Offerta') });
      fireEvent.click(button(send));
      expect((await screen.findAllByText(approved)).length).toBeGreaterThan(0);
      unmount();
      renderCard({ approval: mail('m2', 'Offerta') });
      fireEvent.click(button(decline));
      expect((await screen.findAllByText(not)).length).toBeGreaterThan(0);
      expect(calls.map((call) => call.body)).toEqual([
        { action: 'accept', content: 'gateway_scope:once:mail__send_message' },
        { action: 'decline' },
      ]);
    },
  );

  it('the longer durations say whom they reach, and one of them sends too', async () => {
    renderCard({ approval: mail('m1', 'Offerta') });
    fireEvent.keyDown(button('Other durations'), { key: 'Enter' });
    expect(screen.getAllByRole('menuitem').map((item) => item.textContent)).toEqual([
      'Always send in this chat, to anyone',
      'Always send, tasks included, to anyone',
    ]);
    fireEvent.click(screen.getByRole('menuitem', { name: /in this chat/ }));
    expect((await screen.findAllByText('Approved')).length).toBeGreaterThan(0);
  });

  it('closed lines to one person are told apart by their subject, an open one shows its values', async () => {
    await show(mail('m1', 'Offerta quadri'), mail('m2', 'Ordine 42'), mail('m3', ''));
    const [first, second, third] = items() as [HTMLElement, HTMLElement, HTMLElement];
    expect(first.textContent).not.toContain('Offerta quadri');
    expect(within(first).getByText('for m1')).toBeTruthy();
    expect(within(second).getByRole('button').textContent).toBe(
      'Message to sendanna@x.testOrdine 42',
    );
    expect(within(third).getByRole('button').textContent).toBe('Message to sendanna@x.test');
  });

  it('a message and a deletion in one card each keep their own words', async () => {
    await show(mail('m1', 'Offerta quadri'), deletion, mail('m2', 'Ordine 42'));
    expect(screen.getByRole('form', { name: '3 requests to approve' })).toBeTruthy();
    vi.stubGlobal('fetch', stubResolve(calls, false, 'pending'));
    await press('Send');
    // Nothing has left yet: the turn waits for the other two.
    expect(items()[0]?.textContent).toBe(`Message to sendanna@x.testOfferta quadri${held()}`);

    expect(screen.queryByRole('button', { name: 'Send' })).toBeNull();
    expect(screen.queryByRole('button', { name: "Don't send" })).toBeNull();
    expect(items()[1]?.textContent).toContain('for deletion');
    await press('Decline');
    expect(items()[1]?.textContent).toBe('Delete an eventanna@x.testDeclined');

    vi.stubGlobal('fetch', stubResolve(calls));
    await press("Don't send");
    // The last one stays open, on the values that were not sent.
    expect(items()[2]?.textContent).toMatch(/^Message to sendanna@x\.testNot sent.*for m2$/);
    expect(items()[0]?.textContent).toBe('Message to sendanna@x.testOfferta quadriApproved');
    expect(calls.map(({ url, body }) => `${body.action} ${url.split('/').at(-2) ?? ''}`)).toEqual([
      'accept m1',
      'decline deletion',
      'decline m2',
    ]);
  });

  // A scheduled message under its review waits in a card of its own, which this one cannot see.
  it.each(['en', 'it'])(
    'alone in its card while another waits, in %s: it is held',
    async (language) => {
      await i18n.changeLanguage(language);
      vi.stubGlobal('fetch', stubResolve(calls, false, 'pending'));
      await show(mail('m1', 'Offerta'));
      await press(i18n.t('approval.message.send'));
      expect(screen.getByRole('form').textContent).toContain(held());
      expect(spoken()).toBe(held());
      expect(screen.queryByText(i18n.t('approval.group.approved'))).toBeNull();
    },
  );

  it('an approval that is no message keeps its word while the turn waits', async () => {
    vi.stubGlobal('fetch', stubResolve(calls, false, 'pending'));
    await show(deletion, mail('m1', 'Offerta'));
    await press('Approve once');
    expect(items()[0]?.textContent).toBe('Delete an eventanna@x.testApproved');
    expect(spoken()).toBe('Answered.');
  });

  // The server counts every card after a worker's answer, and none of them holds the worker.
  it.each(['approved', 'pending'])(
    'stays held when a worker’s message is answered: the server says %s',
    async (verdict) => {
      vi.stubGlobal('fetch', stubResolve(calls, false, 'pending'));
      const fromWorker = { ...mail('w1', 'Gita'), source: 'worker-1' };
      await show(mail('m1', 'Offerta'), fromWorker, mail('m2', 'Ordine 42'));
      await press('Send');
      vi.stubGlobal('fetch', stubResolve(calls, false, verdict));
      await press('Send');
      const approved = i18n.t('approval.group.approved');
      expect(items()[0]?.textContent).toContain(held());
      expect(items()[1]?.textContent).toContain(approved);
      expect(items()[1]?.textContent).not.toContain(held());
      expect(spoken()).toBe(approved);
    },
  );

  it('Cancel run takes back a message that was approved and had not left', async () => {
    vi.stubGlobal('fetch', stubResolve(calls, false, 'pending'));
    await show(mail('m1', 'Offerta'), mail('m2', 'Ordine 42'));
    await press('Send');
    vi.stubGlobal('fetch', stubResolve(calls, false, 'terminated'));
    await press('Cancel run');
    for (const item of items()) {
      expect(item.textContent).toContain(i18n.t('approval.group.cancelled'));
      expect(item.textContent).not.toContain(held());
    }
  });

  // Red says an answer destroys something: a message sent is not that.
  const danger = () => screen.queryByRole('img', { name: 'Destructive action' });
  const variant = () => screen.getByRole('form').getAttribute('data-variant');
  const icon = (name: string) => screen.getByRole('form').querySelector(`.lucide-${name}`);

  it.each([
    ['alone', [mail('m1', 'Offerta')]],
    ['with another', [mail('m1', 'Offerta'), mail('m2', 'Ordine 42')]],
  ])(
    'a message %s is not drawn as destructive, and Send is the primary button',
    async (_, rows) => {
      await show(...rows);
      expect(danger()).toBeNull();
      expect(variant()).toBe('default');
      for (const name of ['Send', 'Other durations']) {
        expect(button(name).className).toContain('bg-primary');
      }
    },
  );

  it('a deletion alone keeps its red', async () => {
    await show(deletion);
    expect(danger()).toBeTruthy();
    expect(variant()).toBe('destructive');
    expect(button('Approve once').className).toContain('bg-destructive');
  });

  it('a shared card is red only while a deletion in it waits', async () => {
    await show(mail('m1', 'Offerta'), deletion, mail('m2', 'Ordine 42'));
    expect(danger()).toBeTruthy();
    expect(variant()).toBe('destructive');
    expect(button('Send').className).toContain('bg-primary');
    await press('Send');
    expect(danger()).toBeTruthy();
    expect(button('Approve once').className).toContain('bg-destructive');
    await press('Decline');
    expect(danger()).toBeNull();
    expect(variant()).toBe('default');
    expect(button('Send').className).toContain('bg-primary');
  });

  it('a shared card carries the message icon once the deletion in it is answered', async () => {
    await show(deletion, mail('m1', 'Offerta'), mail('m2', 'Ordine 42'));
    expect(danger()).toBeTruthy();
    await press('Decline');
    expect(icon('message-square-text')).toBeTruthy();
    expect(icon('shield-check')).toBeNull();
  });

  it('a shared card with no message in it keeps its shield, answered or not', async () => {
    const plain = (token: string) =>
      gated(token, 'crm__update_note', {
        title: 'Update a note',
        presentation: {
          key: 'approval.gateway.mutation',
          params: { tool: 'crm__update_note', risk: 'mutating', args: 'note: x' },
        },
      });
    await show(plain('p1'), plain('p2'));
    expect(icon('shield-check')).toBeTruthy();
    await press('Approve once');
    await press('Approve once');
    expect(icon('shield-check')).toBeTruthy();
  });

  it('what is said aloud follows the approval answered', async () => {
    await show(deletion, mail('m1', 'Offerta quadri'));
    await press('Approve once');
    expect(spoken()).toBe('Answered.');
    await press("Don't send");
    expect(spoken()).toBe('Not sent');
  });

  it('has a person’s words: the service, its parts, a yes; a part with no word keeps its name', async () => {
    await i18n.changeLanguage('it');
    const args =
      'original_subject: Preventivo\nfrom: io@x.test\nrecipients: anna@x.test\nbody: Ciao\nno_quote: true\nsurprise: 7';
    await show({
      ...mail('m1', 'Ciao'),
      presentation: {
        key: 'approval.gateway.mutation',
        params: { tool: 'mail__send_message', risk: 'destructive', args, kind: 'reply' },
      },
    });
    expect(screen.getByRole('heading').textContent).toBe('Risposta da inviare');
    expect(screen.getByText('Posta')).toBeTruthy();
    const shown = screen.getByTestId('approval-args');
    expect([...shown.querySelectorAll('dt')].map((dt) => dt.textContent)).toEqual([
      'Mail originale',
      'Da',
      'A',
      'Testo',
      'Senza il testo originale',
      'surprise',
    ]);
    expect(within(shown).getByText('sì')).toBeTruthy();
    expect(document.body.textContent).not.toMatch(/mail__|original_subject|Send a message/);
  });

  it('keeps the title of its server when the kind is not one Aura knows', async () => {
    await i18n.changeLanguage('it');
    await show(mail('m1', 'Ciao'));
    expect(screen.getByRole('heading').textContent).toBe('Messaggio da inviare');
    expect(screen.getByText('Posta · Send a message')).toBeTruthy();
  });
});
