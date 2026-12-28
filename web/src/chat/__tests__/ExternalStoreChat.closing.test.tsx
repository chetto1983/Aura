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

beforeEach(() => {
  reset();
  server.turns = talk(4);
  layOut();
});

afterEach(() => {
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
  it('goes when the answer it speaks of ends', async () => {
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
