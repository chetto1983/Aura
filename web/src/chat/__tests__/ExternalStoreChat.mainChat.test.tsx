import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { APPROVALS_KEY } from '../../approvals/useApprovals';
import { readUnsent } from '../unsentText';
import { row } from './approvalChatHarness';
import { jsonResponse, sendPrompt } from './chatTestHarness';
import {
  answering,
  drawn,
  held,
  MAIN,
  open,
  part,
  PART,
  reset,
  scrollTo,
  server,
  settle,
  talk,
  thread,
} from './mainChatHarness';
import { layOut, PX, putLayoutBack } from './threadLayout';

// The main chat (spec 2026-12-27, 1.6 and 1.7): read from its end, the rest on the way up, and one
// line whatever the device.

beforeEach(() => {
  reset();
  layOut();
});

const action = (key: string) => screen.queryAllByRole('button', { name: i18n.t(key) });

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  putLayoutBack();
  localStorage.clear();
});

describe('the main chat, in parts', () => {
  it('opens on its end, and brings the part before when the reader goes up', async () => {
    open();
    await screen.findByText('turn 40');
    await settle();
    expect(server.asked).toEqual(['?turns=60']);
    expect(drawn()[0]).toBe('turn 31');
    // Looked at: its dot goes, here and on the person's other devices.
    expect(server.sent).toEqual([{ url: `/api/conversations/${MAIN}/seen`, body: { seq: 40 } }]);

    expect(thread().scrollTop).toBe(PART * PX - 600);
    scrollTo(1000);
    await settle();
    expect(server.asked).toHaveLength(1);
    scrollTo(130);
    const under = () => screen.getByText('turn 33').closest('[data-message-id]');
    const before = under()?.getBoundingClientRect().top;
    await screen.findByText('turn 21');
    await settle();
    expect(under()?.getBoundingClientRect().top).toBe(before);
    expect(server.asked).toEqual(['?turns=60', '?before=31&turns=60']);
    expect(drawn()).toEqual(
      talk(40)
        .slice(20)
        .map((t) => t.content),
    );
  });

  it('asks once when the reader reaches the top twice', async () => {
    const wait = held(() => Promise.resolve(part(new URLSearchParams('before=31&turns=60'))));
    open();
    await screen.findByText('turn 40');
    await settle();
    server.answers = [wait.answer];
    scrollTo(100);
    scrollTo(0);
    scrollTo(50);
    expect(await screen.findByText(i18n.t('chat.earlier.loading'))).toBeTruthy();
    scrollTo(0);
    expect(server.asked).toHaveLength(2);
    await act(async () => {
      wait.give();
      await Promise.resolve();
    });
    await screen.findByText('turn 21');
    expect(screen.queryByText(i18n.t('chat.earlier.loading'))).toBeNull();
    expect(server.asked).toHaveLength(2);
  });

  it('goes up to the first message and then asks no more', async () => {
    server.turns = talk(20);
    open();
    await screen.findByText('turn 20');
    await settle();
    scrollTo(0);
    await screen.findByText('turn 1');
    await settle();
    scrollTo(0);
    await settle();
    expect(server.asked).toEqual(['?turns=60', '?before=11&turns=60']);
    expect(drawn()).toEqual(talk(20).map((t) => t.content));
  });

  it('offers to try again when the part did not come, and does not try by itself', async () => {
    open();
    await screen.findByText('turn 40');
    await settle();
    server.answers = [() => Promise.resolve(new Response('', { status: 500 }))];
    scrollTo(0);
    const again = await screen.findByRole('button', { name: i18n.t('chat.earlier.retry') });
    scrollTo(10);
    await settle();
    expect(server.asked).toHaveLength(2);
    fireEvent.click(again);
    await screen.findByText('turn 21');
    expect(screen.queryByRole('button', { name: i18n.t('chat.earlier.retry') })).toBeNull();
  });

  it('leaves a running answer as it is', async () => {
    open();
    await screen.findByText('turn 40');
    await settle();
    const frames = [
      { type: 'RUN_STARTED', threadId: MAIN, runId: 'run-1' },
      { type: 'STATE_DELTA', delta: [{ op: 'add', path: '/head_seq', value: 41 }] },
      { type: 'TEXT_MESSAGE_START', messageId: 'live' },
    ];
    let more: (frame: object) => void = () => undefined;
    let end: () => void = () => undefined;
    const encoder = new TextEncoder();
    const line = (frame: object) =>
      encoder.encode(`data: ${JSON.stringify(frame)}\n\n`) as Uint8Array;
    server.runs = [
      () =>
        Promise.resolve(
          new Response(
            new ReadableStream<Uint8Array>({
              start(controller) {
                for (const frame of frames) controller.enqueue(line(frame));
                more = (frame) => {
                  controller.enqueue(line(frame));
                };
                end = () => {
                  controller.close();
                };
              },
            }),
            { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
          ),
        ),
    ];
    sendPrompt('turn 41');
    await settle();
    await act(async () => {
      more({ type: 'TEXT_MESSAGE_CONTENT', messageId: 'live', delta: 'turn 4' });
      await Promise.resolve();
    });
    scrollTo(0);
    await screen.findByText('turn 21');
    await act(async () => {
      more({ type: 'TEXT_MESSAGE_CONTENT', messageId: 'live', delta: '2' });
      more({ type: 'TEXT_MESSAGE_END', messageId: 'live' });
      more({ type: 'RUN_FINISHED', threadId: MAIN, runId: 'run-1', outcome: { type: 'success' } });
      end();
      await Promise.resolve();
    });
    await screen.findByText('turn 42');
    expect(drawn()).toEqual(
      talk(42)
        .slice(20)
        .map((t) => t.content),
    );
  });

  it('shows what was stored when Aura restarts under an answer', async () => {
    const cut = 'id: 1\ndata: {"type":"RUN_STARTED","threadId":"main-1","runId":"run-1"}\n\n';
    server.runs = [
      () => {
        server.turns = talk(42);
        return Promise.resolve(new Response(cut));
      },
    ];
    open();
    await screen.findByText('turn 40');
    sendPrompt('turn 41');
    const id = () => screen.getByText('turn 41').closest<HTMLElement>('[data-message-id]')?.dataset;
    await screen.findByText('turn 41');
    const before = id()?.messageId;
    await screen.findByText('turn 42', {}, { timeout: 4000 });
    expect(id()?.messageId).toBe(before);
    expect(server.asked.at(-1)).toBe('?from=31');
  });

  it('goes on loading after the reader left while a part was on its way', async () => {
    server.turns = talk(20);
    const view = open();
    await screen.findByText('turn 20');
    await settle();
    server.answers = [held().answer];
    scrollTo(0);
    await screen.findByText(i18n.t('chat.earlier.loading'));
    view.show({ threadId: 'other', mainChat: false });
    await screen.findByText('turn 1');
    view.show({ mainChat: true });
    await waitFor(() => {
      expect(drawn()[0]).toBe('turn 11');
    });
    await settle();
    expect(screen.queryByText(i18n.t('chat.earlier.loading'))).toBeNull();
    scrollTo(0);
    await screen.findByText('turn 1');
  });

  it('puts nothing above a chat whose own end it never drew', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const end = held(() => Promise.resolve(part(new URLSearchParams('turns=60'))));
      server.answers = [held().answer, end.answer];
      const first = held(answering('turn 42', 41, 42));
      server.runs = [first.answer, answering('turn 44', 43, 44)];
      open();
      await act(() => vi.advanceTimersByTimeAsync(100));
      // The first message drops the chat's first read, the second the one that follows it.
      sendPrompt('turn 41');
      await act(() => vi.advanceTimersByTimeAsync(100));
      first.give();
      await screen.findByText('turn 42');
      server.turns = talk(42);
      await act(() => vi.advanceTimersByTimeAsync(21_000));
      expect(server.asked).toHaveLength(2);
      sendPrompt('turn 43');
      await screen.findByText('turn 44');
      server.turns = talk(44);
      await act(async () => {
        end.give();
        await vi.advanceTimersByTimeAsync(100);
      });
      expect(server.asked).toEqual(['?turns=60', '?turns=60']);
      expect(drawn()).toEqual(['turn 41', 'turn 42', 'turn 43', 'turn 44']);
      await act(() => vi.advanceTimersByTimeAsync(21_000));
      expect(drawn().slice(-6)).toEqual(
        talk(44)
          .slice(38)
          .map((t) => t.content),
      );
    } finally {
      vi.useRealTimers();
    }
  });

  it('reads again from the first turn it shows, once a run is over', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      open();
      await screen.findByText('turn 40');
      await act(() => vi.advanceTimersByTimeAsync(100));
      scrollTo(0);
      await screen.findByText('turn 21');
      server.runs = [answering('turn 42', 41, 42)];
      sendPrompt('turn 41');
      await screen.findByText('turn 42');
      server.turns = talk(42);
      await act(() => vi.advanceTimersByTimeAsync(21_000));
      expect(server.asked.at(-1)).toBe('?from=21');
      expect(drawn()).toEqual(
        talk(42)
          .slice(20)
          .map((t) => t.content),
      );
    } finally {
      vi.useRealTimers();
    }
  });

  it('begins with nothing, and keeps all it holds from its first turn on', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      server.turns = [];
      server.runs = [answering('turn 2', 1, 2)];
      open();
      await screen.findByRole('button', {
        name: i18n.t('chat.empty.thread.starters.research.label'),
      });
      sendPrompt('turn 1');
      await screen.findByText('turn 2');
      server.turns = talk(2);
      await act(() => vi.advanceTimersByTimeAsync(21_000));
      expect(server.asked).toEqual(['?turns=60', '?from=1']);
      expect(drawn()).toEqual(['turn 1', 'turn 2']);
    } finally {
      vi.useRealTimers();
    }
  });

  it('takes the part in while a card is answered on the other device', async () => {
    server.approvals = [{ ...row('t-1', 'Send it?'), conversation_id: MAIN }];
    const { client } = open();
    await screen.findByText('Send it?');
    const wait = held(() => Promise.resolve(part(new URLSearchParams('before=31&turns=60'))));
    server.answers = [wait.answer];
    scrollTo(0);
    await screen.findByText(i18n.t('chat.earlier.loading'));
    server.approvals = [];
    await act(() => client.invalidateQueries({ queryKey: [APPROVALS_KEY] }));
    await waitFor(() => {
      expect(screen.queryByText('Send it?')).toBeNull();
    });
    wait.give();
    await screen.findByText('turn 21');
    expect(drawn()).toEqual(
      talk(40)
        .slice(20)
        .map((t) => t.content),
    );
  });

  it('fills the page when its end is a few lines', async () => {
    server.answers = [() => Promise.resolve(part(new URLSearchParams('turns=1')))];
    open();
    await screen.findByText('turn 29');
    expect(server.asked).toEqual(['?turns=60', '?before=39&turns=60']);
  });

  it('waits to be told which chat it is, and then reads it once', async () => {
    const view = open({ mainChat: 'unknown' });
    await settle();
    expect(server.asked).toEqual([]);
    expect(screen.getAllByText(i18n.t('conversations.loading'))).toHaveLength(1);
    view.show({ mainChat: true });
    await screen.findByText('turn 40');
    expect(server.asked).toEqual(['?turns=60']);
  });

  it.each(['unknown', true] as const)(
    'never reads it whole, even when a worker reports as it opens (%s)',
    async (mainChat) => {
      const view = open({ mainChat }, { run_id: 'run-9', status: 'finished' });
      await settle();
      view.show({ mainChat: true });
      await screen.findByText('turn 40');
      await settle();
      expect(new Set(server.asked)).toEqual(new Set(['?turns=60']));
      expect(drawn()).toHaveLength(PART);
    },
  );

  it('reads its end after a message sent before it was known which chat it is', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const answer = held(answering('turn 42', 41, 42));
      server.runs = [answer.answer];
      const view = open({ mainChat: 'unknown' });
      sendPrompt('turn 41');
      await act(() => vi.advanceTimersByTimeAsync(100));
      answer.give();
      await screen.findByText('turn 42');
      server.turns = talk(42);
      view.show({ mainChat: true });
      await act(() => vi.advanceTimersByTimeAsync(21_000));
      expect(server.asked).toEqual(['?turns=60']);
      expect(drawn().at(-1)).toBe('turn 42');
    } finally {
      vi.useRealTimers();
    }
  });

  it('reads another chat whole', async () => {
    open({ threadId: 'other', mainChat: false });
    await screen.findByText('turn 1');
    scrollTo(0);
    await settle();
    expect(server.asked).toEqual(['?from=1']);
  });
});

describe('the main chat, on two devices', () => {
  it('shows one line after both have written from the same screen', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      server.turns = talk(2);
      const said = (words: string, seq: number) => () => {
        server.turns = [
          ...server.turns,
          { seq, role: 'user', content: words },
          { seq: seq + 1, role: 'assistant', content: `turn ${String(seq + 1)}` },
        ];
        return answering(`turn ${String(seq + 1)}`, seq, seq + 1)();
      };
      server.runs = [said('Hello from the phone', 3), said('Hello from the computer', 5)];
      const phone = open();
      const computer = open();
      await waitFor(() => {
        expect(drawn(phone.page)).toEqual(['turn 1', 'turn 2']);
        expect(drawn(computer.page)).toEqual(['turn 1', 'turn 2']);
      });
      phone.send('Hello from the phone');
      await screen.findByText('turn 4');
      computer.send('Hello from the computer');
      await screen.findByText('turn 6');
      expect(drawn(computer.page)).toEqual([
        'turn 1',
        'turn 2',
        'Hello from the computer',
        'turn 6',
      ]);

      await act(() => vi.advanceTimersByTimeAsync(41_000));
      const line = [
        'turn 1',
        'turn 2',
        'Hello from the phone',
        'turn 4',
        'Hello from the computer',
        'turn 6',
      ];
      expect(drawn(phone.page)).toEqual(line);
      expect(drawn(computer.page)).toEqual(line);
      expect(screen.queryByText(/\d \/ \d/)).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it('draws branches stored before the rule as one line', async () => {
    server.turns = talk(4);
    server.answers = [
      () =>
        Promise.resolve(
          jsonResponse({
            type: 'MESSAGES_SNAPSHOT',
            messages: [
              { id: 'msg-1', parentId: null, role: 'user', content: 'turn 1' },
              { id: 'msg-2', parentId: 'msg-1', role: 'assistant', content: 'turn 2' },
              { id: 'msg-3', parentId: 'msg-1', role: 'assistant', content: 'turn 3' },
              { id: 'msg-4', parentId: 'msg-2', role: 'user', content: 'turn 4' },
            ],
            firstSeq: 1,
            earlier: false,
          }),
        ),
    ];
    open();
    await screen.findByText('turn 4');
    expect(drawn()).toEqual(['turn 1', 'turn 2', 'turn 3', 'turn 4']);
  });

  it('gives a message sent while the other device waits for its answer to that run', async () => {
    server.turns = talk(2);
    open();
    await screen.findByText('turn 2');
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
    expect(screen.getAllByText('Hello from the computer')).toHaveLength(1);
    expect(screen.queryByText('busy')).toBeNull();
    expect(screen.getByPlaceholderText<HTMLTextAreaElement>('Ask Aura').value).toBe('');
  });

  it('sends the message as its own turn when that run has just ended', async () => {
    server.turns = talk(2);
    server.runs = [
      () => Promise.resolve(new Response('busy', { status: 409 })),
      answering('turn 4', 3, 4),
    ];
    open();
    await screen.findByText('turn 2');
    await settle();
    sendPrompt('turn 3');
    await screen.findByText('turn 4', {}, { timeout: 4000 });
    expect(server.sent.filter(({ url }) => url === '/agent/run')).toHaveLength(2);
    expect(drawn()).toEqual(['turn 1', 'turn 2', 'turn 3', 'turn 4']);
  });

  it('gives the text back when the chat stays busy', async () => {
    server.turns = talk(2);
    open();
    await screen.findByText('turn 2');
    await settle();
    sendPrompt('turn 3');
    await waitFor(
      () => {
        expect(readUnsent(MAIN)).toBe('turn 3');
      },
      { timeout: 6000 },
    );
  }, 10_000);
});

describe('what a message of the main chat offers', () => {
  it('has neither an edit nor another answer, and keeps copy', async () => {
    server.turns = talk(4);
    open();
    await screen.findByText('turn 4');
    expect(action('chat.action.edit')).toHaveLength(0);
    expect(action('chat.action.reload')).toHaveLength(0);
    expect(action('chat.action.copy')).toHaveLength(4);
  });

  it('has them in any other chat', async () => {
    server.turns = talk(4);
    open({ threadId: 'other', mainChat: false });
    await screen.findByText('turn 4');
    expect(action('chat.action.edit')).toHaveLength(2);
    expect(action('chat.action.reload')).toHaveLength(2);
  });
});
