import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, within } from '@testing-library/react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import '../../i18n/i18n';
import { isSentEdits, sentArgs } from '../../approvals/sentEdits';
import { snapshotToThreadMessages } from '../sseAdapter_snapshot';
import {
  answer,
  end,
  FINISHED,
  liveRun,
  must,
  round,
  rowButton,
  rows,
  say,
  setup,
  start,
} from './workHarness';

// A message corrected in its card, on the row of the call that sent it (spec 2026-12-22 "edit before
// sending"): live, while the history still says the call waits, and after a reload.

const TOOL = 'mail__send_message';
const MODEL = '{"subject":"Offerta","to":"anna@x.test"}';
const SENT = '{"subject":"Offerta 2","to":"anna@x.test"}';
const EDITS = [{ name: 'subject', value: 'Offerta 2' }];
const named = {
  type: 'CUSTOM',
  name: 'aura.tool_edits',
  value: { tool_call_id: 'M', edits: EDITS },
};

/** The history around the call: accepted and still to run, or over. */
function history(state: 'accepted' | 'over', edits: unknown = EDITS): ThreadMessageLike[] {
  const marks = {
    function: { name: TOOL, arguments: MODEL },
    parked: true,
    edits,
    ...(state === 'accepted' ? { awaitingInput: true } : {}),
  };
  return snapshotToThreadMessages({
    type: 'MESSAGES_SNAPSHOT',
    messages: [
      { id: 'msg-0', role: 'user', content: 'go' },
      ...round(1, [{ id: 'M', marks, ...(state === 'accepted' ? { result: null } : {}) }]),
      ...(state === 'over' ? [answer()] : []),
    ],
  });
}

afterEach(() => {
  vi.unstubAllGlobals();
});

const row = () => {
  expect(rows()).toHaveLength(1);
  return must(rows()[0]);
};
function expectEdited() {
  expect(rowButton(row()).textContent).toContain('Offerta 2');
  expect(rowButton(row()).textContent).toContain('Edited');
  fireEvent.click(rowButton(row()));
  const body = within(screen.getByTestId('tool-body'));
  expect(body.getByText('subject')).toBeTruthy();
  expect(body.getByText('Offerta 2')).toBeTruthy();
  expect(body.queryByText(/"Offerta"/)).toBeNull();
}

describe('the row of a message corrected before it left', () => {
  it('says so as soon as the send starts, in the run that sends it', () => {
    setup(liveRun()(...start('M', TOOL, 1000, SENT), named));
    expectEdited();
  });

  it('keeps it when its call is drawn where it was asked about', () => {
    const waiting = history('accepted');
    const run = liveRun(waiting);
    const view = setup(run(...start('M', TOOL, 1000, SENT), named));
    expectEdited();
    view.show(run(...end('M', 2000), ...say('t', 'Sent.'), FINISHED));
    expect(rowButton(row()).textContent).toContain('Edited');
  });

  // The dedup guard answers the second of two equal sends with no start, so with no such frame.
  it('takes it from the history when the run does not name it', () => {
    setup(liveRun(history('accepted'))(...end('M', 2000), FINISHED));
    expectEdited();
  });

  it.each(['accepted', 'over'] as const)('says so after a reload, %s', (state) => {
    setup({ messages: history(state) });
    expectEdited();
  });

  it('says nothing of a call nobody edited, or of a field it cannot read', () => {
    for (const edits of [undefined, [], [{ name: 'subject' }], 'subject']) {
      expect(isSentEdits(edits)).toBe(false);
    }
    setup({ messages: history('over', []) });
    expect(rowButton(row()).textContent).toContain('Offerta');
    expect(rowButton(row()).textContent).not.toContain('Edited');
  });

  it('says how much of a long text it does not show', () => {
    setup({
      messages: history('over', [{ name: 'subject', value: 'Offerta 2', omittedChars: 808 }]),
    });
    fireEvent.click(rowButton(row()));
    expect(screen.getByText(/808 more characters not shown/)).toBeTruthy();
  });
});

describe('sentArgs', () => {
  it('puts the texts sent in the call, and leaves what it cannot read as it is', () => {
    expect(sentArgs(MODEL, EDITS)).toBe(SENT);
    expect(sentArgs(MODEL, [{ name: 'body', value: 'x' }])).toBe(MODEL);
    const nested = '{"quote":{"subject":"Prima"}}';
    expect(sentArgs(nested, EDITS)).toBe(nested);
    expect(sentArgs('{"subject":"Off', EDITS)).toBe('{"subject":"Off');
    expect(sentArgs('["a"]', EDITS)).toBe('["a"]');
    expect(sentArgs(MODEL, [{ name: 'subject', value: 'cut', omittedChars: 3 }])).toContain(
      '"cut…"',
    );
  });
});
