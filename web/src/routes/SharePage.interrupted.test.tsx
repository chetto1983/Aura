import { act, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n/i18n';
import type { Snapshot } from '../chat/share/shareTypes';
import { SharePage } from './SharePage';

// Migration 0164 on the share page: a turn the runner wrote for a round that ended with no answer
// carries its reason code, and the page says the reason in its reader's language instead of the
// English text it stores. The reader cannot send the question again, so there is no retry line.

const NOTICE =
  '[run interrupted before it produced an answer: the model did not answer in time; the question above is unanswered — send it again to retry]';

function snapshotWith(interrupted: string | undefined): Snapshot {
  return {
    schema_version: 1,
    title: 'Rapporto',
    model: 'm',
    created_at: '2026-11-29T09:00:00.000Z',
    snapshot_at: '2026-11-30T09:00:00.000Z',
    turns: [
      { seq: 0, role: 'user', text: 'riassumi il rapporto' },
      {
        seq: 1,
        role: 'assistant',
        text: NOTICE,
        ...(interrupted === undefined ? {} : { interrupted }),
      },
    ],
    artifacts: [],
  };
}

function serveShare(snapshot: Snapshot) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve(snapshot),
      } as unknown as Response),
    ),
  );
  return render(
    <MemoryRouter initialEntries={['/s/tok-1']}>
      <Routes>
        <Route path="/s/:token" element={<SharePage tier="public" />} />
      </Routes>
    </MemoryRouter>,
  );
}

async function answerTurn(): Promise<HTMLElement> {
  await waitFor(() => {
    expect(screen.getAllByRole('article')).toHaveLength(2);
  });
  const turn = screen.getAllByRole('article')[1];
  if (turn === undefined) throw new Error('no answer turn');
  return turn;
}

describe('SharePage: an interrupted round', () => {
  afterEach(async () => {
    vi.unstubAllGlobals();
    await act(async () => {
      await i18n.changeLanguage('en');
    });
  });

  it('says the reason in Italian, without the English text or a retry', async () => {
    await act(async () => {
      await i18n.changeLanguage('it');
    });
    serveShare(snapshotWith('timeout'));
    const turn = await answerTurn();
    const notice = turn.querySelector('[data-interrupted-reason="timeout"]');
    expect(notice?.textContent).toBe('Il modello non ha risposto in tempo.');
    expect(turn.textContent).not.toContain('run interrupted');
  });

  it('says it in English for an English reader', async () => {
    serveShare(snapshotWith('stopped'));
    const turn = await answerTurn();
    expect(turn.querySelector('[data-interrupted-reason="stopped"]')?.textContent).toBe(
      'The run was stopped before it produced an answer.',
    );
  });

  it('shows the text as before for a share minted before the code, or an unknown one', async () => {
    for (const interrupted of [undefined, 'meteor']) {
      const { unmount } = serveShare(snapshotWith(interrupted));
      const turn = await answerTurn();
      expect(turn.textContent).toContain(NOTICE);
      expect(turn.querySelector('[data-interrupted-reason]')).toBeNull();
      unmount();
    }
  });
});
