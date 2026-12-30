import { act, fireEvent, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import type { ElicitationItem } from '../../questions/useThreadElicitations';
import { THREAD_ATTRIBUTE } from '../useHeldCard';
import {
  answer,
  call,
  end,
  FINISHED,
  history,
  line,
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
} from './workHarness';

// A turn's work in one line, live and from the history. What a pause and the refresh at a run's
// end do to it is in WorkLine.history.test.tsx.

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("a turn's work", () => {
  it('closed by default, with steps, duration and every outcome that is not a success', () => {
    const run = liveRun();
    setup(
      run(
        ...call('a', 'web_search', 1000, 2000),
        ...start('b', 'web_fetch', 2000),
        ...end('b', 3000, 'error'),
        ...start('e', 'web_search', 5000),
        ...end('e', 6000, 'refused'),
        ...call('f', 'web_search', 6000, 21000),
        FINISHED,
      ),
    );
    expect(lineText()).toBe('Worked for 20 s · 4 steps · 1 failed · 1 refused');
    expect(lineButton().getAttribute('aria-expanded')).toBe('false');
    expect(steps().hidden).toBe(true);
    expect(screen.getByText('1 failed').className).toContain('text-danger');
    expect(screen.getByText('1 refused').className).toContain('text-text-muted');
  });

  it('a call that ended with no known result is on the closed line, and so is its row', () => {
    setup({
      messages: history(
        ...round(1, [
          { id: 'a' },
          {
            id: 'b',
            name: 'mail__send_message',
            marks: { parked: true },
            result: { isError: true, outcomeUnknown: true },
          },
        ]),
        answer(),
      ),
    });
    expect(lineText()).toBe('2 steps · 1 with no known result');
    expect(screen.getByText('1 with no known result').className).toContain('text-warning');
    expect(rows()[1]?.textContent).toContain('No known result');
  });

  // A command killed half way may have written, sent or deleted something.
  it('a command cancelled while it ran counts as one with no known result', () => {
    const run = liveRun();
    setup(
      run(
        ...call('a', 'web_search', 1000, 2000),
        ...call('b', 'shell_exec', 2000, 3000),
        {
          type: 'CUSTOM',
          name: 'aura.display',
          value: { type: 'code', tool_call_id: 'b', code: { body: '', cancelled: true } },
        },
        FINISHED,
      ),
    );
    expect(lineText()).toBe('Worked for 2 s · 2 steps · 1 with no known result');
    expect(rows()[1]?.textContent).toContain('Canceled');
  });

  it('while running names the running step, and reasoning while the model thinks', () => {
    const run = liveRun();
    const view = setup(run(...start('a', 'web_search', Date.now())));
    expect(screen.queryByTestId('work-line')).toBeNull();

    view.show(run(...end('a', Date.now()), ...start('b', 'shell_exec', Date.now(), '')));
    expect(lineText()).toContain('Working');
    expect(screen.getByTestId('work-current').textContent).toBe('Command');
    view.show(run({ type: 'TOOL_CALL_ARGS', toolCallId: 'b', delta: '{"command":"date"}' }));
    expect(screen.getByTestId('work-current').textContent).toBe('Command: date');

    // The model thinks for as long as it takes: the call that ended is not what is going on.
    view.show(run(...end('b', Date.now())));
    expect(screen.getByTestId('work-current').textContent).toBe('Reasoning');
    fireEvent.click(lineButton());
    expect(screen.queryByTestId('work-current')).toBeNull();
  });

  // A message sent mid run comes after the reply that still streams.
  it('goes on while a message sent meanwhile waits its turn', () => {
    const run = liveRun();
    run(...call('a', 'web_search', 1000, 2000), ...call('b', 'web_search', 2000, 3000));
    const { messages } = run();
    const sent = { ...must(messages[0]), id: 'steer' };
    const view = setup({ messages: [...messages, sent], running: true });
    expect(lineText()).toContain('Working');
    view.show({ messages: [...run(PAUSED).messages, sent] });
    expect(lineText()).toBe('Paused · waiting for you');
  });

  it('counts whole seconds while it runs', () => {
    vi.useFakeTimers({ now: 10_000 });
    const run = liveRun();
    setup(run(...call('a', 'web_search', 4850, 5000), ...start('b', 'web_fetch', 5000)));
    expect(lineText()).toBe('Working · 5 s');
    expect(within(must(rows()[1])).getByTestId('tool-elapsed').textContent).toBe('5 s');
  });

  it('a single call draws its row and no line', () => {
    const run = liveRun();
    setup(run(...call('a', 'web_search', 1, 2), FINISHED));
    expect(rows()).toHaveLength(1);
    expect(screen.queryByTestId('work-line')).toBeNull();
    expect(steps().hidden).toBe(false);
  });

  it('reasoning alone draws its rows and no line, with its time', () => {
    const run = liveRun();
    setup(run(...think('r1', 'one', 1000, 3000), ...think('r2', 'two', 3000, 4000), FINISHED));
    expect(screen.queryByTestId('work-line')).toBeNull();
    expect(steps().hidden).toBe(false);
    const pills = screen.getAllByTestId('reasoning-pill');
    expect(pills.map((pill) => rowButton(pill).textContent)).toEqual([
      'Reasoning2 s',
      'Reasoning1 s',
    ]);
  });

  it('reasoning beside calls is a row and no step, and says no time', () => {
    setup({
      messages: history(
        ...round(1, [{ id: 'a' }, { id: 'b' }]),
        answer({ reasoning: 'thought', reasoningDurationMs: 22000 }),
      ),
    });
    expect(lineText()).toBe('2 steps');
    fireEvent.click(lineButton());
    expect(rowButton(screen.getByTestId('reasoning-pill')).textContent).toBe('Reasoning');
  });

  it('stays open, and so does an opened row, as steps arrive and when it finishes', () => {
    const run = liveRun();
    const view = setup(
      run(...call('a', 'web_search', 1000, 2000), ...start('b', 'web_fetch', 2000)),
    );
    fireEvent.click(lineButton());
    fireEvent.click(rowButton(rows()[0]));

    view.show(
      run(...end('b', 3000), ...think('r', 'hm', 3000, 4000), ...start('c', 'board', 4000)),
    );
    view.show(run(...end('c', 5000), FINISHED));
    expect(lineButton().getAttribute('aria-expanded')).toBe('true');
    expect(rows().map((row) => rowButton(row).getAttribute('aria-expanded'))).toEqual([
      'true',
      'false',
      'false',
    ]);
  });

  it.each([
    ['a reasoning', 'reasoning-pill', think('r', 'thinking about it', 1000, 2000)],
    ['a call', 'tool-row', start('a', 'web_search', 1000)],
  ])('%s row opened on its own stays in view, focused, when the line comes', (_, testId, first) => {
    const run = liveRun();
    const view = setup(run(...first));
    const row = screen.getByTestId(testId);
    rowButton(row).focus();
    fireEvent.click(rowButton(row));

    view.show(run(...end('a', 2000), ...start('b', 'web_fetch', 2000)));
    expect(screen.getAllByTestId(testId)[0]).toBe(row);
    expect(rowButton(row).getAttribute('aria-expanded')).toBe('true');
    expect(steps().hidden).toBe(false);
    expect(document.activeElement).toBe(rowButton(row));
    expect(lineButton().getAttribute('aria-expanded')).toBe('true');
  });

  // The last line of a thread opens below the fold, under the composer.
  it('opening it by hand brings its rows into view, and a step that arrives does not', async () => {
    const run = liveRun();
    const viewport = document.createElement('div');
    viewport.setAttribute(THREAD_ATTRIBUTE, '');
    document.body.append(viewport);
    const view = setup(
      run(...call('a', 'web_search', 1000, 2000), ...start('b', 'web_fetch', 2000)),
      [],
      viewport,
    );
    const box = (top: number, bottom: number) => () => ({ top, bottom }) as DOMRect;
    viewport.getBoundingClientRect = box(0, 500);
    screen.getByTestId('work-run').getBoundingClientRect = box(450, 600);
    const frame = () => act(() => new Promise((resolve) => requestAnimationFrame(resolve)));

    fireEvent.click(lineButton());
    await frame();
    expect(viewport.scrollTop).toBe(100);
    view.show(run(...end('b', 3000), ...start('c', 'board', 4000)));
    await frame();
    expect(viewport.scrollTop).toBe(100);
    fireEvent.click(lineButton());
    await frame();
    expect(viewport.scrollTop).toBe(100);
    viewport.remove();
  });

  it('a row opened and closed again on its own leaves the line closed', () => {
    const run = liveRun();
    const view = setup(run(...start('a', 'web_search', 1000)));
    fireEvent.click(rowButton(rows()[0]));
    fireEvent.click(rowButton(rows()[0]));
    view.show(run(...end('a', 2000), ...start('b', 'web_fetch', 2000)));
    expect(lineButton().getAttribute('aria-expanded')).toBe('false');
  });

  it('history says the steps without a duration', () => {
    setup({ messages: history(...round(1, [{ id: 'a' }]), ...round(3, [{ id: 'b' }]), answer()) });
    expect(lineText()).toBe('2 steps');
    fireEvent.click(lineButton());
    expect(rows()).toHaveLength(2);
  });

  it('form receipts stay visible while closed', () => {
    const receipt: ElicitationItem = {
      question: {
        run_id: 'run-1',
        id: 'q',
        server: 'calendar',
        tool: 'pick',
        tool_call_id: 'b',
        message: 'Which calendar?',
        fields: [],
        deadline: '2026-12-23T13:20:00Z',
      },
      outcome: 'accepted',
    };
    setup({ messages: history(...round(1, [{ id: 'a' }, { id: 'b' }]), answer()) }, [receipt]);
    expect(steps().hidden).toBe(true);
    const run = screen.getByTestId('work-run');
    expect(within(run).getByText('Which calendar?')).toBeTruthy();
    expect(steps().contains(within(run).getByText('Which calendar?'))).toBe(false);
  });

  it('answer text splits the work in two lines, and a delivered file stays in the thread', () => {
    const run = liveRun();
    setup(
      run(
        ...call('a', 'web_search', 1, 2),
        ...call('b', 'web_search', 2, 3),
        ...say('t', 'Halfway.'),
        ...call('c', 'send_file', 3, 4),
        {
          type: 'CUSTOM',
          name: 'aura.display',
          value: {
            type: 'local_artifact',
            tool_call_id: 'c',
            artifact: { filename: 'report.xlsx', asset_id: 'as-1' },
          },
        },
        ...call('d', 'web_search', 4, 5),
        ...call('e', 'web_search', 5, 6),
        FINISHED,
      ),
    );
    expect(screen.getAllByTestId('work-line')).toHaveLength(2);
    expect(screen.getByText('report.xlsx')).toBeTruthy();
  });

  it('a turn of 40 steps is one line', () => {
    const made = Array.from({ length: 40 }, (_, i) => round(2 * i + 1, [{ id: `c${String(i)}` }]));
    setup({ messages: history(...made.flat(), answer()) });
    expect(screen.getAllByTestId('work-line')).toHaveLength(1);
    expect(lineText()).toBe('40 steps');
    expect(document.querySelectorAll('[data-message-role="assistant"].hidden')).toHaveLength(39);
  });

  it('a call id that comes back in another turn or round opens neither twin', () => {
    setup({
      messages: history(
        ...round(1, [{ id: 'x' }]),
        ...round(3, [{ id: 'x' }]),
        answer(),
        { id: 'msg-91', role: 'user', content: 'again' },
        ...round(92, [{ id: 'x' }, { id: 'y' }]),
      ),
    });
    const [one, two] = screen.getAllByTestId('work-line');
    fireEvent.click(within(must(one)).getByRole('button'));
    expect(within(must(two)).getByRole('button').getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(rowButton(rows()[0]));
    expect(rows().map((row) => rowButton(row).getAttribute('aria-expanded'))).toEqual([
      'true',
      'false',
      'false',
      'false',
    ]);
  });

  it('a cleared store closes what another branch or thread would inherit', () => {
    const view = setup({ messages: history(...round(1, [{ id: 'a' }, { id: 'b' }]), answer()) });
    fireEvent.click(lineButton());
    act(() => {
      view.store.clear();
    });
    expect(lineButton().getAttribute('aria-expanded')).toBe('false');
    expect(line()).toBeTruthy();
  });
});

describe("a step's subject", () => {
  const UUID = '3f2b8c1a-9d4e-4f6a-8b2c-1a2b3c4d5e6f';
  const ids = /3f2b8c1a|call_cafe|feedbeef/;

  it.each([
    ['document_open', { document_id: UUID }, 'Document read'],
    ['read_tool_output', { tool_call_id: 'call_cafe' }, 'Result read'],
    ['tool_poll', { task_id: UUID }, 'Job check'],
    ['swarm_status', { child_id: 'w1-feedbeef' }, 'Agents status'],
  ])('%s: the running line and the head of its row hold no id', (name, args, label) => {
    const run = liveRun();
    setup(
      run(...call('z', 'web_search', 100, 900), ...start('a', name, 1000, JSON.stringify(args))),
    );
    expect(line().textContent).toContain(label);
    expect(line().textContent).not.toMatch(ids);
    fireEvent.click(lineButton());
    expect(rows()[1]?.querySelector('button')?.textContent).toContain(label);
    expect(rows()[1]?.querySelector('button')?.textContent).not.toMatch(ids);
  });
});
