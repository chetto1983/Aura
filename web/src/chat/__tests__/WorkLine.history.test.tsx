import type { ThreadMessageLike } from '@assistant-ui/react';
import { fireEvent, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { stopRunning } from '../ExternalStoreChat_folds';
import { withHistory } from '../workers/useWorkerReportRefresh';
import {
  answer,
  asked,
  call,
  end,
  FINISHED,
  history,
  lineButton,
  lineText,
  liveRun,
  must,
  PAUSED,
  round,
  rowButton,
  rows,
  say,
  setup,
  start,
  steps,
  think,
  withheld,
} from './workHarness';
import type { Thread } from './WorkThread';

// What a pause does to a turn's line, and the refresh that puts the history in place of the live
// messages at the end of every run, a paused one included (useWorkerReportRefresh).

const drawnRuns: string[] = [];
vi.mock('../../questions/ToolCallReceipts', async (original) => ({
  ...(await original<object>()),
  // The last child of a run: it renders when its run does.
  ToolCallReceipts: ({ toolCallIds }: { readonly toolCallIds: readonly string[] }) => {
    drawnRuns.push(toolCallIds.join(','));
    return null;
  },
}));

afterEach(() => {
  vi.unstubAllGlobals();
});

const refreshed = (thread: Thread, messages: ThreadMessageLike[]): Thread => ({
  messages: withHistory(thread.messages, messages),
});

// The server stamps RUN_ERROR with the time of the event before it (translator.go, eventTime), so
// how long the model was waited for in between is not known here.
describe('a run cut short after its last step', () => {
  const work = [...call('a', 'web_search', 1000, 2000), ...call('b', 'web_fetch', 2000, 2500)];
  const timedOut = { type: 'RUN_ERROR', message: 'deadline exceeded', timestamp: 2500 };

  it('says its steps and no duration, live and once history says why', () => {
    const thread = liveRun()(...work, timedOut);
    const view = setup(thread);
    expect(lineText()).toBe('2 steps');
    const stored = history(
      ...round(1, [{ id: 'a' }]),
      ...round(3, [{ id: 'b', name: 'web_fetch' }]),
      answer({ content: '[run interrupted]', interrupted: 'timeout' }),
    );
    view.show(refreshed(thread, stored));
    expect(screen.getByText(/did not answer in time/)).toBeTruthy();
    expect(lineText()).toBe('2 steps');
  });

  it('says no duration either when the person stopped it', () => {
    const { messages } = liveRun()(...work);
    setup({ messages: stopRunning([...messages]) });
    expect(lineText()).toBe('2 steps');
  });

  it('keeps the duration of work whose answer had begun', () => {
    setup(liveRun()(...work, ...say('t', 'It is'), timedOut));
    expect(lineText()).toBe('Worked for 1.5 s · 2 steps');
  });
});

describe('the refresh at the end of a run', () => {
  const live = () =>
    liveRun()(
      ...think('r1', 'first', 1000, 2000),
      ...call('a', 'web_search', 2000, 5000),
      ...think('r2', 'then', 5000, 6000),
      ...call('b', 'web_fetch', 6000, 9000),
      ...think('r3', 'at last', 9000, 25000),
      ...say('t', 'Answer.'),
      FINISHED,
    );
  const stored = () =>
    history(
      ...round(1, [{ id: 'a' }]),
      ...round(3, [{ id: 'b', name: 'web_fetch' }]),
      answer({ reasoning: 'at last', reasoningDurationMs: 24000 }),
    );

  it('changes nothing on the line, and a page reload has no times', () => {
    const thread = live();
    const view = setup(thread);
    expect(lineText()).toBe('Worked for 24 s · 2 steps');
    const once = refreshed(thread, stored());
    view.show(once);
    expect(lineText()).toBe('Worked for 24 s · 2 steps');
    expect(within(must(rows()[0])).getByTestId('tool-elapsed').textContent).toBe('3 s');
    view.show(refreshed(once, stored()));
    expect(lineText()).toBe('Worked for 24 s · 2 steps');

    view.show({ messages: stored() });
    expect(lineText()).toBe('2 steps');
    expect(within(must(rows()[0])).queryByTestId('tool-elapsed')).toBeNull();
  });

  it('lends no time to the same id in another turn', () => {
    const thread = live();
    const again = (messages: ThreadMessageLike[]) => [
      ...messages,
      { id: 'u2', role: 'user' as const, content: [{ type: 'text' as const, text: 'more' }] },
    ];
    const next = liveRun(again([...thread.messages]), 'second')(
      ...call('z', 'board', 30000, 31000),
      ...call('y', 'board', 31000, 32000),
      FINISHED,
    );
    setup(
      refreshed(
        next,
        history(
          ...round(1, [{ id: 'a' }]),
          ...round(3, [{ id: 'b' }]),
          answer(),
          { id: 'msg-91', role: 'user', content: 'more' },
          ...round(92, [{ id: 'a' }, { id: 'b' }]),
        ),
      ),
    );
    const texts = screen
      .getAllByTestId('work-line')
      .map((line) => within(line).getByRole('button').textContent);
    expect(texts).toEqual(['Worked for 24 s · 2 steps', '2 steps']);
  });

  it('keeps the opened line in place, with the focus in it', () => {
    const thread = live();
    const view = setup(thread);
    fireEvent.click(lineButton());
    const row = must(rows()[1]);
    fireEvent.click(rowButton(row));
    rowButton(row).focus();

    view.show(refreshed(thread, stored()));
    expect(lineButton().getAttribute('aria-expanded')).toBe('true');
    expect(rows()[1]).toBe(row);
    expect(rowButton(row).getAttribute('aria-expanded')).toBe('true');
    expect(document.activeElement).toBe(rowButton(row));
  });

  // The history has no reasoning for a round that called a tool, so the row before the preamble
  // goes, and the line after it is the first of its turn.
  it('keeps the opened line after a reasoning row the history does not have', () => {
    const run = liveRun();
    const thread = run(
      ...think('r1', 'first', 1000, 2000),
      ...say('p', 'Let me look.'),
      ...call('a', 'web_search', 2000, 3000),
      ...call('b', 'web_search', 3000, 4000),
      ...say('t', 'Answer.'),
      FINISHED,
    );
    const view = setup(thread);
    fireEvent.click(lineButton());
    view.show(
      refreshed(
        thread,
        history(...round(1, [{ id: 'a' }, { id: 'b' }], { content: 'Let me look.' }), answer()),
      ),
    );
    expect(lineButton().getAttribute('aria-expanded')).toBe('true');
  });

  it('keeps open a line that was opened by its first reasoning row alone', () => {
    const run = liveRun();
    const view = setup(run(...think('r1', 'first', 1000, 2000)));
    fireEvent.click(rowButton(screen.getByTestId('reasoning-pill')));
    const thread = run(
      ...call('a', 'web_search', 2000, 5000),
      ...call('b', 'web_fetch', 6000, 9000),
      ...say('t', 'Answer.'),
      FINISHED,
    );
    view.show(thread);
    view.show(refreshed(thread, stored()));
    expect(lineButton().getAttribute('aria-expanded')).toBe('true');
  });
});

describe('a pause', () => {
  it.each([
    ['one step', call('a', 'web_search', 1000, 2000)],
    ['several, one held', [...call('a', 'web_search', 1000, 2000), ...end('c', 2000, 'held')]],
  ])('says it waits after %s, before the history brings the call asked about', (_, frames) => {
    setup(liveRun()(...frames, PAUSED));
    expect(lineText()).toContain('Paused · waiting for you');
    expect(lineText()).not.toContain('Worked');
    expect(steps().hidden).toBe(true);
  });

  it('with no step before it draws no line', () => {
    const view = setup(liveRun()(...say('t', 'Shall I send it?'), PAUSED));
    expect(screen.queryByTestId('work-line')).toBeNull();
    view.show({ messages: history(...round(1, [asked('b')])) });
    expect(screen.queryByTestId('work-line')).toBeNull();
    expect(rows()).toHaveLength(1);
  });

  it('that steps and a preamble precede still says it waits', () => {
    const thread = liveRun()(
      ...call('a', 'web_search', 1000, 2000),
      ...call('c', 'web_search', 2000, 3000),
      ...say('t', 'I send it now.'),
      PAUSED,
    );
    const view = setup(thread);
    expect(lineText()).toBe('Paused · waiting for you');
    view.show(
      refreshed(
        thread,
        history(
          ...round(1, [{ id: 'a' }, { id: 'c' }]),
          ...round(4, [asked('b')], { content: 'I send it now.' }),
        ),
      ),
    );
    expect(lineText()).toBe('Paused · waiting for you');
  });

  it('goes from waiting to working to done without closing, and says no duration', () => {
    const run = liveRun();
    const stopped = run(...call('a', 'web_search', 1000, 2000), PAUSED);
    const view = setup(stopped);
    const waiting = refreshed(stopped, history(...round(1, [{ id: 'a' }, asked('b')])));
    view.show(waiting);
    expect(lineText()).toBe('Paused · waiting for you');
    expect(rows()).toHaveLength(2);
    fireEvent.click(lineButton());
    const row = must(rows()[1]);

    // The resumed run has a message before it has a frame.
    const resumed = liveRun(waiting.messages, 'resumed');
    view.show(resumed());
    expect(lineText()).toBe('Working');
    view.show(resumed(...start('b', 'mail__send_message', 300_000)));
    expect(lineText()).toBe('Working');
    expect(rows()[1]).toBe(row);
    view.show(resumed(...end('b', 301_000)));
    expect(rows()).toHaveLength(2);
    expect(lineText()).toBe('Working');

    const done = resumed(...call('c', 'board', 302_000, 303_000), ...say('t', 'Sent.'), FINISHED);
    view.show(done);
    expect(lineText()).toBe('3 steps');
    view.show(
      refreshed(
        done,
        history(
          ...round(1, [
            { id: 'a' },
            { id: 'b', name: 'mail__send_message', marks: { parked: true } },
          ]),
          ...round(4, [{ id: 'c', name: 'board' }]),
          answer({ content: 'Sent.' }),
        ),
      ),
    );
    expect(lineText()).toBe('3 steps');
    expect(lineButton().getAttribute('aria-expanded')).toBe('true');
    // Each call keeps its own time.
    expect(rows().map((r) => within(r).getByTestId('tool-elapsed').textContent)).toEqual([
      '1 s',
      '1 s',
      '1 s',
    ]);
  });

  it('keeps the name of an approved call the dedup guard answered', () => {
    const waiting = history(...round(1, [{ id: 'a' }, asked('b')]));
    setup(liveRun(waiting, 'resumed')(...end('b', 3000), FINISHED));
    expect(lineText()).toBe('2 steps');
    expect(rows()[1]?.textContent).toContain('mail__send_message');
  });

  it('answered while the refresh never came still ends as done', () => {
    const run = liveRun();
    const stopped = run(...call('a', 'web_search', 1000, 2000), PAUSED);
    const resumed = liveRun(stopped.messages, 'resumed');
    const view = setup(resumed(...start('b', 'mail__send_message', 300_000)));
    expect(lineText()).toBe('Working');
    view.show(resumed(...end('b', 301_000), ...say('t', 'Sent.'), FINISHED));
    expect(lineText()).toBe('2 steps');
  });

  it('answered as a question is one step more, done', () => {
    const waiting = history(
      ...round(1, [{ id: 'a' }]),
      ...round(3, [{ id: 'q', name: 'ask_user', marks: { awaitingInput: true }, result: null }]),
    );
    const view = setup({ messages: waiting });
    expect(lineText()).toBe('Paused · waiting for you');
    view.show(liveRun(waiting, 'resumed')(...say('t', 'Thanks.'), FINISHED));
    expect(lineText()).toBe('2 steps');
    expect(rows()[1]?.textContent).toContain('Done');
  });

  it('answered as a withheld message says no outcome until the history does', () => {
    const waiting = history(...round(1, [{ id: 'a' }, withheld('w')]));
    const view = setup({ messages: waiting });
    expect(lineText()).toBe('Paused · waiting for you');
    const resumed = liveRun(waiting, 'resumed');
    view.show(resumed({ type: 'TEXT_MESSAGE_START', messageId: 't' }));
    expect(rows()[1]?.textContent).toContain('No known result');
    view.show(resumed(...say('t', 'All right.'), FINISHED));
    expect(lineText()).toBe('2 steps · 1 with no known result');
  });

  it('says in its row that the call waits', () => {
    setup({ messages: history(...round(1, [{ id: 'a' }, asked('b')])) });
    expect(rows()[1]?.textContent).toContain('waiting for you');
    expect(rows()[1]?.textContent).not.toContain('Running');
  });

  // The accepted arguments come back in another key order, and the row names the first.
  it('shows the same words for an approved call before and while it runs', () => {
    const args = '{"subject":"After reload","body":"proof"}';
    const waiting = history(
      ...round(1, [
        { id: 'a' },
        {
          ...asked('b'),
          marks: { ...asked('b').marks, function: { name: 'mail__send_message', arguments: args } },
        },
      ]),
    );
    const view = setup({ messages: waiting });
    expect(rows()[1]?.textContent).toContain('After reload');
    view.show(
      liveRun(
        waiting,
        'resumed',
      )(...start('b', 'mail__send_message', 3000, '{"body":"proof","subject":"After reload"}')),
    );
    expect(screen.getByTestId('work-current').textContent).toContain('After reload');
    expect(rows()[1]?.textContent).toContain('After reload');
  });

  it('a second pause, for a call with the same id, waits again', () => {
    const waiting = history(...round(1, [{ id: 'a' }, asked('b')]));
    const again = liveRun(waiting, 'resumed')(
      ...call('b', 'mail__send_message', 3000, 4000),
      PAUSED,
    );
    const view = setup(again);
    expect(lineText()).toBe('Paused · waiting for you');
    view.show(
      refreshed(
        again,
        history(
          ...round(1, [
            { id: 'a' },
            { id: 'b', name: 'mail__send_message', marks: { parked: true } },
          ]),
          ...round(4, [asked('b')]),
        ),
      ),
    );
    expect(lineText()).toBe('Paused · waiting for you');
    expect(rows()).toHaveLength(3);
  });

  it('never leaves out a call that already ended, though a later round reuses its id', () => {
    const refusedOnce = history(
      ...round(1, [
        { id: 'a' },
        { id: 'b', marks: { parked: true }, result: { isError: true, refused: true } },
      ]),
    );
    setup(
      liveRun(refusedOnce, 'resumed')(...call('b', 'mail__send_message', 3000, 4000), FINISHED),
    );
    expect(lineText()).toBe('3 steps · 1 refused');
  });
});

it('a streamed token draws again only the run it belongs to', () => {
  const before = history(...round(1, [{ id: 'old' }, { id: 'older' }]), answer(), {
    id: 'msg-91',
    role: 'user',
    content: 'more',
  });
  const run = liveRun(before);
  const view = setup(
    run(
      ...call('a', 'web_search', 1000, 2000),
      ...call('b', 'web_search', 2000, 3000),
      ...say('t', 'Halfway.'),
      ...start('c', 'shell_exec', 3000, ''),
    ),
  );
  drawnRuns.length = 0;
  view.show(run({ type: 'TOOL_CALL_ARGS', toolCallId: 'c', delta: '{"command":"da' }));
  view.show(run({ type: 'TOOL_CALL_ARGS', toolCallId: 'c', delta: 'te"}' }));
  expect(new Set(drawnRuns)).toEqual(new Set(['c']));
  drawnRuns.length = 0;
  view.show(run(...end('c', 4000), ...say('s', 'And ')));
  view.show(run({ type: 'TEXT_MESSAGE_CONTENT', messageId: 's', delta: 'done.' }));
  expect(drawnRuns.filter((ids) => ids !== 'c')).toEqual([]);
});

// Call ids repeat across turns, so the turn has to be the same one wherever it stands.
describe('turns that come above', () => {
  const above = (messages: readonly ThreadMessageLike[]) =>
    messages.map((message) => ({ ...message, id: `above-${message.id ?? ''}` }));
  const opened = () =>
    screen
      .getAllByTestId('work-line')
      .map((line) => within(line).getByRole('button').getAttribute('aria-expanded'));
  const turn = history(...round(1, [{ id: 'a' }, { id: 'b' }]), answer());

  it('leave the opened line open, and open no other', () => {
    const view = setup({ messages: turn });
    fireEvent.click(lineButton());
    fireEvent.click(rowButton(rows()[1]));
    view.show({ messages: [...above(turn), ...turn] });
    expect(opened()).toEqual(['false', 'true']);
    const openRows = rows().map((row) => rowButton(row).getAttribute('aria-expanded'));
    expect(openRows).toEqual(['false', 'false', 'false', 'true']);
  });

  it('open none of theirs when neither begins with a question', () => {
    const work = turn.slice(1);
    const view = setup({ messages: work });
    fireEvent.click(lineButton());
    view.show({ messages: [...above(work), ...work] });
    expect(opened()[0]).toBe('false');
  });

  it('take no time from the turn this page watched', () => {
    const numbered = (message: ThreadMessageLike, backendSeq: number) => ({
      ...message,
      metadata: { custom: { ...message.metadata?.custom, backendSeq } },
    });
    const thread = liveRun()(
      ...call('a', 'web_search', 1000, 2000),
      ...call('b', 'web_fetch', 2000, 25000),
      ...say('t', 'Answer.'),
      FINISHED,
    );
    const messages = thread.messages.map((message, i) => numbered(message, 11 + i));
    setup(
      refreshed(
        { messages },
        history(
          ...round(1, [{ id: 'a' }, { id: 'b' }]),
          answer({ id: 'msg-4' }),
          { id: 'msg-11', role: 'user', content: 'go' },
          ...round(12, [{ id: 'a' }, { id: 'b', name: 'web_fetch' }]),
          answer({ id: 'msg-15' }),
        ),
      ),
    );
    const texts = screen
      .getAllByTestId('work-line')
      .map((line) => within(line).getByRole('button').textContent);
    expect(texts).toEqual(['2 steps', 'Worked for 24 s · 2 steps']);
  });
});
