import { act, configure, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { row } from './approvalChatHarness';
import { jsonResponse, sendPrompt } from './chatTestHarness';
import {
  answering,
  drawn,
  held,
  MAIN,
  open,
  part,
  reset,
  scrollTo,
  server,
  settle,
  talk,
  thread,
} from './mainChatHarness';
import { layOut, PX, putLayoutBack } from './threadLayout';

vi.mock('../voice/AutoSpeak', () => ({ AutoSpeak: () => <i data-testid="reads-aloud" /> }));

// A page of the main chat holds a stretch of it, never all of it (spec 2026-12-27, 1.6): an old
// message opens with those around it, and the end comes back in place of them.

// Each case draws up to 240 messages: seconds of work in jsdom, more on a busy machine.
const CASE_MS = 30_000;

beforeAll(() => {
  configure({ asyncUtilTimeout: 10_000 });
});

afterAll(() => {
  configure({ asyncUtilTimeout: 1000 });
});

beforeEach(() => {
  reset();
  server.turns = talk(200);
  layOut();
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  putLayoutBack();
  localStorage.clear();
});

const at = (seq: number, nonce = 1) => ({
  mainChat: true,
  openAt: { threadId: MAIN, seq, nonce },
});
const from = (first: number, last: number) =>
  talk(last)
    .slice(first - 1)
    .map((t) => t.content);
const marked = () => document.querySelector('[data-search-hit]')?.textContent;
const opened = (seq: number) =>
  waitFor(() => {
    expect(marked() ?? '').toContain(`turn ${String(seq)}`);
  });
const pill = () => screen.queryByRole('button', { name: i18n.t('chat.backToLatest') });
const arrow = () => screen.queryByRole('button', { name: i18n.t('chat.scrollToEnd') });
const waits = () => i18n.t('chat.presence.needsInput');
/** A press from the keyboard: a finger's or a mouse's has a `detail`. */
const goBack = () => {
  const button = pill();
  if (button === null) throw new Error('no way back');
  fireEvent.click(button);
};
const toBottom = () => {
  scrollTo(thread().scrollHeight - 600);
};
const topOf = (text: string) =>
  screen.getByText(text).closest('[data-message-id]')?.getBoundingClientRect().top;
const seen = () => server.sent.filter(({ url }) => url.endsWith('/seen')).map(({ body }) => body);

describe('an old message', { timeout: CASE_MS }, () => {
  it('from the first day of 2,000 turns opens with two reads and few messages', async () => {
    server.whole = true;
    server.turns = talk(2000);
    open(at(5));
    await opened(5);
    await settle();
    expect(server.asked).toEqual(['?turns=60', '?from=1&turns=60']);
    expect(drawn().length).toBeLessThanOrEqual(150);
    expect(drawn()[0]).toBe('turn 1');
    expect(drawn().at(-1)).toBe('turn 60');
  });

  it('opens with some before it and some after, and grows both ways under a still finger', async () => {
    open(at(101));
    await opened(101);
    await settle();
    expect(server.asked).toEqual(['?turns=60', '?from=91&turns=60']);
    expect(drawn()).toEqual(from(91, 110));
    expect(topOf('turn 101')).toBeGreaterThanOrEqual(0);
    expect(topOf('turn 101')).toBeLessThan(600);

    toBottom();
    const last = topOf('turn 110');
    await screen.findByText('turn 111');
    await settle();
    expect(server.asked.slice(2)).toEqual(['?from=111&turns=60']);
    expect(drawn()).toEqual(from(91, 130));
    expect(topOf('turn 110')).toBe(last);

    scrollTo(100);
    const first = topOf('turn 91');
    await screen.findByText('turn 90');
    await settle();
    expect(server.asked.slice(3)).toEqual(['?before=91&turns=60']);
    expect(drawn()).toEqual(from(81, 130));
    expect(topOf('turn 91')).toBe(first);
  });

  it('joins the end when the reader goes down to it', async () => {
    server.turns = talk(60);
    open(at(15));
    await opened(15);
    await settle();
    expect(drawn()).toEqual(from(5, 24));
    toBottom();
    await screen.findByText('turn 44');
    await settle();
    expect(pill()).not.toBeNull();
    toBottom();
    const last = topOf('turn 44');
    await screen.findByText('turn 60');
    await settle();
    expect(drawn()).toEqual(from(5, 60));
    expect(topOf('turn 44')).toBe(last);
    expect(pill()).toBeNull();
    expect(server.asked).toHaveLength(4);
    toBottom();
    await settle();
    expect(server.asked).toHaveLength(4);
  });

  it('joins the end at once when it is near', async () => {
    server.turns = talk(40);
    open(at(25));
    await opened(25);
    await settle();
    expect(server.asked).toEqual(['?turns=60', '?from=15&turns=60']);
    expect(drawn()).toEqual(from(15, 40));
    expect(pill()).toBeNull();
  });

  it('says that more is on its way at the bottom, and offers to try again', async () => {
    open(at(101));
    await opened(101);
    await settle();
    const wait = held();
    server.answers = [wait.answer];
    toBottom();
    await screen.findByText(i18n.t('chat.later.loading'));
    toBottom();
    expect(server.asked).toHaveLength(3);
    wait.give();
    const again = await screen.findByRole('button', { name: i18n.t('chat.later.retry') });
    toBottom();
    await settle();
    expect(server.asked).toHaveLength(3);
    fireEvent.click(again);
    await screen.findByText('turn 130');
    expect(drawn()).toEqual(from(91, 130));
  });

  it('can be asked for again when it did not come', async () => {
    const wait = held();
    server.answers = [() => Promise.resolve(part(new URLSearchParams('turns=60'))), wait.answer];
    open(at(101));
    await screen.findByText('turn 200');
    await settle();
    wait.give();
    fireEvent.click(await screen.findByRole('button', { name: i18n.t('chat.earlier.retry') }));
    await opened(101);
    expect(server.asked).toEqual(['?turns=60', '?from=91&turns=60', '?from=91&turns=60']);
  });

  it('is asked for from its own turn when a long run fills the stretch before it', async () => {
    server.answers = [
      () => Promise.resolve(part(new URLSearchParams('turns=60'))),
      () => Promise.resolve(part(new URLSearchParams('from=91&turns=4'))),
    ];
    open(at(101));
    await opened(101);
    expect(server.asked.slice(0, 3)).toEqual([
      '?turns=60',
      '?from=91&turns=60',
      '?from=101&turns=60',
    ]);
  });

  it('takes the place of another, and of the end', async () => {
    const view = open(at(101));
    await opened(101);
    await settle();
    view.show(at(105, 2));
    await opened(105);
    expect(server.asked).toHaveLength(2);
    view.show(at(21, 3));
    await opened(21);
    expect(drawn()).toEqual(from(11, 30));
    expect(server.asked).toHaveLength(3);
    view.show(at(195, 4));
    await opened(195);
    expect(drawn()).toEqual(from(191, 200));
    expect(server.asked).toHaveLength(3);
  });

  it('draws no card that waits, says that one does, and shows it at the end', async () => {
    server.approvals = [{ ...row('t-1', 'Send it?'), conversation_id: MAIN }];
    open(at(101));
    await opened(101);
    await settle();
    expect(screen.queryByText('Send it?')).toBeNull();
    // The box is locked until the card is answered.
    fireEvent.click(await screen.findByRole('button', { name: waits() }));
    await screen.findByText('Send it?');
    expect(drawn()).toEqual(from(191, 200));
  });
});

describe('turns of the past', { timeout: CASE_MS }, () => {
  it('are not read aloud as a new answer', async () => {
    open(at(101));
    await opened(101);
    expect(screen.queryByTestId('reads-aloud')).toBeNull();
    goBack();
    expect(screen.queryByTestId('reads-aloud')).not.toBeNull();
  });

  it('show what became of a file sent with them', async () => {
    const file = {
      id: 'file-1',
      file_name: 'offer.pdf',
      mime_type: 'application/pdf',
      status: 'failed',
    };
    const respond = globalThis.fetch;
    vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
      if (url === '/api/assets/file-1/retry')
        return Promise.resolve(jsonResponse({ ...file, status: 'complete' }));
      if (url.startsWith('/api/assets')) return Promise.resolve(jsonResponse([file]));
      return respond(url, init);
    });
    server.turns = talk(200).map((t) => (t.seq === 101 ? { ...t, attachmentIds: ['file-1'] } : t));
    open(at(101));
    await opened(101);
    const again = () => screen.queryByRole('button', { name: i18n.t('chat.attachments.retry') });
    const button = again();
    if (button === null) throw new Error('no retry');
    fireEvent.click(button);
    await waitFor(() => {
      expect(again()).toBeNull();
    });
    expect(screen.getByText('offer.pdf')).toBeTruthy();
  });
});

describe('the way back to the latest', { timeout: CASE_MS }, () => {
  it('takes one press, and what came meanwhile is there', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      open(at(101));
      await opened(101);
      expect(arrow()).toBeNull();
      server.turns = talk(202);
      await act(() => vi.advanceTimersByTimeAsync(41_000));
      expect(drawn()).toEqual(from(91, 110));
      expect(seen()).toEqual([]);
      goBack();
      expect(await screen.findByText('turn 202')).toBeTruthy();
      expect(drawn()).toEqual(from(191, 202));
      expect(pill()).toBeNull();
      await act(() => vi.advanceTimersByTimeAsync(1500));
      expect(thread().scrollTop).toBe(12 * PX - 600);
      expect(seen()).toEqual([{ seq: 202 }]);
    } finally {
      vi.useRealTimers();
    }
  });

  it('puts the focus in the box when pressed from the keyboard, and not at a tap', async () => {
    const view = open(at(101));
    await opened(101);
    const tapped = pill();
    if (tapped === null) throw new Error('no way back');
    tapped.focus();
    fireEvent.click(tapped, { detail: 1 });
    await screen.findByText('turn 200');
    await settle();
    expect(document.activeElement).toBe(document.body);

    view.show(at(101, 2));
    await opened(101);
    pill()?.focus();
    goBack();
    await screen.findByText('turn 200');
    await settle();
    expect(document.activeElement).toBe(screen.getByPlaceholderText('Ask Aura'));
  });

  it('puts the focus on the thread when the box is locked', async () => {
    server.approvals = [{ ...row('t-1', 'Send it?'), conversation_id: MAIN }];
    open(at(101));
    await opened(101);
    const button = await screen.findByRole('button', { name: waits() });
    button.focus();
    fireEvent.click(button);
    await screen.findByText('Send it?');
    expect(document.activeElement).toBe(thread());
  });

  it('is a message sent, too', async () => {
    server.runs = [answering('turn 202', 201, 202)];
    open(at(101));
    await opened(101);
    sendPrompt('turn 201');
    await screen.findByText('turn 202');
    await settle();
    expect(drawn()).toEqual(from(191, 202));
    expect(pill()).toBeNull();
    expect(thread().scrollTop).toBe(12 * PX - 600);
  });

  it('is a message for a run of another device, too', async () => {
    open(at(101));
    await opened(101);
    await settle();
    server.live = 'run-of-the-phone';
    sendPrompt('Hello from the computer');
    await waitFor(() => {
      expect(server.sent.at(-1)).toEqual({
        url: '/agent/runs/run-of-the-phone/steer',
        body: { text: 'Hello from the computer' },
      });
    });
    await settle();
    expect(drawn()).toEqual([...from(191, 200), 'Hello from the computer']);
  });

  it('shows the answer of a run that ended while the reader was in the past', async () => {
    const wait = held(answering('turn 202', 201, 202));
    server.runs = [wait.answer];
    const view = open();
    await screen.findByText('turn 200');
    await settle();
    sendPrompt('turn 201');
    await screen.findByText('turn 201');
    view.show(at(101));
    await opened(101);
    await settle();
    const place = thread().scrollTop;
    server.turns = talk(202);
    await act(async () => {
      wait.give();
      await Promise.resolve();
    });
    await settle(1200);
    expect(drawn()).toEqual(from(91, 110));
    expect(thread().scrollTop).toBe(place);
    goBack();
    await screen.findByText('turn 202');
    await settle();
    expect(drawn()).toEqual(from(191, 202));
  });

  it('keeps the reader in place when the end they reach has an answer on its way', async () => {
    server.turns = talk(40);
    server.runs = [held().answer];
    const view = open();
    await screen.findByText('turn 40');
    await settle();
    sendPrompt('turn 41');
    await screen.findByText('turn 41');
    view.show(at(5));
    await opened(5);
    await settle();
    toBottom();
    const last = topOf('turn 20');
    await screen.findByText('turn 41');
    await settle();
    // The answer, still empty.
    expect(drawn()).toEqual([...from(1, 41), '']);
    expect(topOf('turn 20')).toBe(last);
  });

  it('is to leave the chat and come back', async () => {
    server.turns = talk(60);
    const view = open(at(15));
    await opened(15);
    view.show({ threadId: 'other', mainChat: false });
    await waitFor(() => {
      expect(drawn()).toHaveLength(60);
    });
    view.show({ mainChat: true });
    await waitFor(() => {
      expect(drawn()).toEqual(from(51, 60));
    });
    expect(pill()).toBeNull();
    expect(server.asked).toEqual(['?turns=60', '?from=5&turns=60', '?from=1', '?turns=60']);
  });
});

describe('a page that holds more than three parts', { timeout: CASE_MS }, () => {
  const goUp = async () => {
    server.whole = true;
    server.turns = talk(400);
    open();
    await screen.findByText('turn 400');
    await settle();
    for (const first of [281, 221, 161]) {
      scrollTo(0);
      await screen.findByText(`turn ${String(first)}`);
      await settle();
    }
    expect(drawn()).toEqual(from(161, 400));
    toBottom();
    await settle();
    expect(drawn()).toHaveLength(240);
    scrollTo(3000);
  };

  it('keeps the last one at the press of the arrow', async () => {
    await goUp();
    const way = arrow();
    if (way === null) throw new Error('no arrow');
    fireEvent.click(way);
    await settle();
    expect(drawn()).toEqual(from(341, 400));
    expect(thread().scrollTop).toBe(60 * PX - 600);
    scrollTo(0);
    await screen.findByText('turn 281');
    expect(server.asked.at(-1)).toBe('?before=341&turns=60');
  });

  it('keeps the last one when a message is sent', async () => {
    await goUp();
    server.runs = [answering('turn 402', 401, 402)];
    sendPrompt('turn 401');
    await screen.findByText('turn 402');
    await settle();
    expect(drawn()).toEqual(from(341, 402));
  });
});
