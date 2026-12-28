import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../../../i18n/i18n';
import type { ComposerSkillRow } from '../../composer/api';
import {
  answering,
  drawn,
  held,
  MAIN,
  open,
  reset,
  server,
  settle,
  talk,
} from '../../__tests__/mainChatHarness';
import { layOut, putLayoutBack } from '../../__tests__/threadLayout';

const SKILLS: readonly ComposerSkillRow[] = [];
vi.mock('../../composer/useComposerSkills', () => ({ useComposerSkills: () => SKILLS }));

const LINE = 'Aura starts fresh from here';
const CLEAR = `/api/conversations/${MAIN}/clear`;
const FOUR = ['turn 1', 'turn 2', 'turn 3', 'turn 4'];

/** What the chat draws from top to bottom, the line among the messages. */
const talkWithLine = () =>
  [...document.querySelectorAll<HTMLElement>('[data-message-id], [data-clear-line]')].map((el) =>
    el.hasAttribute('data-clear-line') ? '---' : (/turn \d+/.exec(el.textContent)?.[0] ?? ''),
  );
const theLine = () => document.querySelector('[data-clear-line]');
const line = () =>
  waitFor(() => {
    expect(theLine()?.textContent).toBe(LINE);
  });
const posted = () => server.sent.map(({ url }) => url).filter((url) => !url.endsWith('/seen'));
const spoken = () =>
  screen.queryAllByRole('status').filter((region) => region.textContent.includes(LINE)).length;
const box = () => screen.getByPlaceholderText<HTMLTextAreaElement>('Ask Aura');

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

describe('/clear', () => {
  it('typed whole and sent runs, sends no message and draws the line at once', async () => {
    const page = open();
    await screen.findByText('turn 4');
    page.send('/clear');
    await line();
    expect(talkWithLine()).toEqual([...FOUR, '---']);
    expect(posted()).toEqual([CLEAR]);
    expect(box().value).toBe('');
  });

  it('is said once, and the line itself stays', async () => {
    const page = open();
    await screen.findByText('turn 4');
    expect(spoken()).toBe(0);
    page.send('/clear');
    await line();
    expect(spoken()).toBe(1);
    await waitFor(
      () => {
        expect(spoken()).toBe(0);
      },
      { timeout: 6000 },
    );
    expect(theLine()).not.toBeNull();
  }, 10_000);

  it('stands before what comes after it, a result that arrives by itself included', async () => {
    server.cleared = 4;
    server.turns = [...talk(4), { seq: 5, role: 'assistant', content: 'turn 5' }];
    server.runs = [answering('turn 7', 6, 7)];
    const page = open();
    await screen.findByText('turn 5');
    await line();
    page.send('turn 6');
    await screen.findByText('turn 7');
    expect(talkWithLine()).toEqual([...FOUR, '---', 'turn 5', 'turn 6', 'turn 7']);
    // Read back with the chat, it is not news.
    expect(spoken()).toBe(0);
  });

  it('pressed twice stands where the second was', async () => {
    server.runs = [answering('turn 6', 5, 6)];
    const page = open();
    await screen.findByText('turn 4');
    page.send('/clear');
    await line();
    page.send('turn 5');
    await screen.findByText('turn 6');
    server.turns = talk(6);
    page.send('/clear');
    await waitFor(() => {
      expect(talkWithLine().at(-1)).toBe('---');
    });
    expect(talkWithLine().filter((row) => row === '---')).toHaveLength(1);
  });

  it('takes the mark of an earlier summary away', async () => {
    server.compacted = true;
    const page = open();
    await screen.findByTestId('compaction-marker');
    page.send('/clear');
    await line();
    await waitFor(() => {
      expect(screen.queryByTestId('compaction-marker')).toBeNull();
    });
  });

  it.each([
    [409, 'Aura is answering. Try again when she has finished.'],
    [423, 'A request is waiting for your answer. Answer it, then try again.'],
    [500, 'It did not work. Try again.'],
  ])('refused with %i says why and changes nothing', async (status, words) => {
    server.clearStatus = status;
    const page = open();
    await screen.findByText('turn 4');
    page.send('/clear');
    expect((await screen.findByRole('alert')).textContent).toContain(words);
    expect(talkWithLine()).toEqual(FOUR);
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
    await waitFor(() => {
      expect(screen.queryByRole('alert')).toBeNull();
    });
  });

  it('typed while an answer runs is refused, not given to the answer', async () => {
    const run = held(answering('turn 6', 5, 6));
    server.runs = [run.answer];
    server.clearStatus = 409;
    const page = open();
    await screen.findByText('turn 4');
    page.send('turn 5');
    await screen.findByText('turn 5');
    page.send('/clear');
    await screen.findByRole('alert');
    expect(posted()).toEqual(['/agent/run', CLEAR]);
    expect(box().value).toBe('');
    await act(async () => {
      run.give();
      await Promise.resolve();
    });
    await screen.findByText('turn 6');
  });

  it('chosen in the menu while an answer runs is not given to the answer either', async () => {
    server.runs = [held().answer];
    server.clearStatus = 409;
    const page = open();
    await screen.findByText('turn 4');
    page.send('turn 5');
    await screen.findByText('turn 5');
    page.send('/cle');
    await screen.findByRole('alert');
    expect(posted()).toEqual(['/agent/run', CLEAR]);
    expect(box().value).toBe('');
  });

  it('with words after it is a message', async () => {
    server.runs = [answering('turn 6', 5, 6)];
    const page = open();
    await screen.findByText('turn 4');
    page.send('/clear the table for me');
    await screen.findByText('turn 6');
    expect(posted()).toEqual(['/agent/run']);
  });

  it('pressed on another device shows here at the next look', async () => {
    open();
    await screen.findByText('turn 4');
    await settle();
    server.cleared = 4;
    act(() => {
      document.dispatchEvent(new Event('visibilitychange'));
    });
    await line();
    expect(talkWithLine().at(-1)).toBe('---');
    expect(spoken()).toBe(0);
  });

  it('from among old messages goes to the end, where the line is', async () => {
    server.turns = talk(200);
    const page = open({ mainChat: true, openAt: { threadId: MAIN, seq: 5, nonce: 1 } });
    await waitFor(() => {
      expect(drawn()).toContain('turn 5');
    });
    await settle();
    page.send('/clear');
    await line();
    expect(talkWithLine().slice(-2)).toEqual(['turn 200', '---']);
  });

  it('is not drawn under a stretch of the past that ends before it', async () => {
    server.turns = talk(200);
    server.cleared = 200;
    open({ mainChat: true, openAt: { threadId: MAIN, seq: 5, nonce: 1 } });
    await waitFor(() => {
      expect(drawn()).toContain('turn 5');
    });
    await settle();
    expect(theLine()).toBeNull();
  });

  it('draws nothing in a chat with nothing said', async () => {
    server.turns = [];
    const page = open();
    await settle();
    page.send('/clear');
    await waitFor(() => {
      expect(posted()).toEqual([CLEAR]);
    });
    await settle();
    expect(theLine()).toBeNull();
    expect(spoken()).toBe(0);
  });

  it('tells the footer that what the model reads begins again', async () => {
    const onUsage = vi.fn();
    const page = open({ mainChat: true, onUsage });
    await screen.findByText('turn 4');
    await settle();
    onUsage.mockClear();
    page.send('/clear');
    await line();
    await waitFor(() => {
      expect(onUsage).toHaveBeenCalledWith(
        expect.objectContaining({ phase: 'idle', usage: undefined }),
      );
    });
  });
});
