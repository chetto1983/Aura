import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import type { ComposerSkillRow } from '../composer/api';
import { answering, held, open, reset, server, settle, talk } from './mainChatHarness';
import { layOut, putLayoutBack } from './threadLayout';

const SKILLS: readonly ComposerSkillRow[] = [];
vi.mock('../composer/useComposerSkills', () => ({ useComposerSkills: () => SKILLS }));

const NEARLY = 'This chat is nearly full';
const failure = { TS: '', Action: 'compaction_failed_hard_drop', PairsDropped: 2 };

const refusal = () => screen.queryByRole('alert');
const refused = () => screen.findByRole('alert');
const gone = () =>
  waitFor(() => {
    expect(refusal()).toBeNull();
  });
/** Lets the time a refusal is on screen for go by. */
const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

beforeEach(() => {
  reset();
  server.turns = talk(4);
  layOut();
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  putLayoutBack();
  localStorage.clear();
});

async function chat() {
  const page = open();
  await screen.findByText('turn 4');
  return page;
}

describe('why a command did not happen', () => {
  it('stays five seconds, then goes, when the answer it speaks of ends at once', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const run = held(answering('turn 6', 5, 6));
    server.runs = [run.answer];
    server.clearStatus = 409;
    const page = await chat();
    page.send('turn 5');
    await screen.findByText('turn 5');
    page.send('/clear');
    await refused();
    await act(async () => {
      run.give();
      await Promise.resolve();
    });
    await screen.findByText('turn 6');
    await wait(4000);
    expect(refusal()).not.toBeNull();
    await wait(1000);
    await gone();
  });

  it('goes too when it arrives after the answer it speaks of has ended', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const run = held(answering('turn 6', 5, 6));
    const late = held(() => Promise.resolve(new Response('no', { status: 409 })));
    server.runs = [run.answer];
    const serve = fetch;
    vi.stubGlobal('fetch', (url: string, init?: RequestInit) =>
      url.endsWith('/clear') ? late.answer() : serve(url, init),
    );
    const page = await chat();
    page.send('turn 5');
    await screen.findByText('turn 5');
    page.send('/clear');
    await act(async () => {
      run.give();
      await Promise.resolve();
    });
    await screen.findByText('turn 6');
    await wait(100);
    await act(async () => {
      late.give();
      await Promise.resolve();
    });
    await refused();
    await wait(5000);
    await gone();
  });

  it('goes when the answer it speaks of was on another device and ends', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    server.clearStatus = 409;
    const page = await chat();
    // The page has not read the run the other device started.
    server.live = 'run-9';
    page.send('/clear');
    await refused();
    await wait(5000);
    expect(refusal()).not.toBeNull();
    server.live = undefined;
    await act(() => page.client.invalidateQueries());
    await gone();
  });

  // The thread is also held by results, wakes and cards written with no run to watch.
  it('goes after its five seconds when no run can be seen to speak of', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    server.clearStatus = 409;
    const page = await chat();
    page.send('/clear');
    await refused();
    await wait(4000);
    expect(refusal()).not.toBeNull();
    await wait(1000);
    await gone();
  });

  it.each(['/clear', '/compact'])('of %s goes when the person sends anything', async (command) => {
    server.clearStatus = 500;
    server.compactStatus = 422;
    server.runs = [answering('turn 6', 5, 6)];
    const page = await chat();
    page.send(command);
    await refused();
    page.send('turn 5');
    await screen.findByText('turn 6');
    await gone();
  });

  it('goes when another command runs', async () => {
    server.clearStatus = 500;
    server.compactStatus = 422;
    const page = await chat();
    page.send('/clear');
    expect((await refused()).textContent).toContain('It did not work');
    page.send('/compact');
    await waitFor(() => {
      expect(screen.getAllByRole('alert')).toHaveLength(1);
      expect(refusal()?.textContent).not.toContain('It did not work');
    });
    server.clearStatus = 200;
    page.send('/clear');
    await gone();
  });

  it('for a waiting card goes when the card is answered', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    server.clearStatus = 423;
    const page = await chat();
    page.send('/clear');
    await refused();
    // Another device raised the card the refusal speaks of.
    server.approvals = [
      { token: 'card-1', conversation_id: 'main-1', kind: 'input', question: 'Which one?' },
    ] as unknown as typeof server.approvals;
    await act(() => page.client.invalidateQueries());
    await screen.findByText('Which one?');
    await settle();
    expect(refusal()).not.toBeNull();
    server.approvals = [];
    await act(() => page.client.invalidateQueries());
    await wait(5000);
    await gone();
  });
});

describe('the line that the chat is nearly full', () => {
  it.each(['/clear', '/compact'])('goes at once with a good %s', async (command) => {
    server.fill = 2_000_000;
    server.rot = [failure];
    const page = await chat();
    await screen.findByText(NEARLY);
    page.send(command);
    await waitFor(() => {
      expect(within(page.page).queryByText(NEARLY)).toBeNull();
    });
  });
});

describe('a refusal that was closed', () => {
  it('leaves a command that works say so', async () => {
    server.clearStatus = 500;
    const page = await chat();
    page.send('/clear');
    fireEvent.click(within(await refused()).getByRole('button', { name: 'Dismiss' }));
    await gone();
    server.clearStatus = 200;
    page.send('/clear');
    await waitFor(() => {
      expect(document.querySelector('[data-clear-line]')).not.toBeNull();
    });
  });
});

describe('the summary’s line', () => {
  it('is drawn in an opened stretch of the past that holds its place', async () => {
    server.turns = talk(200);
    server.compacted = true;
    open({ mainChat: true, openAt: { threadId: 'main-1', seq: 5, nonce: 1 } });
    await screen.findByText('turn 5');
    expect(await screen.findByTestId('compaction-marker')).not.toBeNull();
  });
});
