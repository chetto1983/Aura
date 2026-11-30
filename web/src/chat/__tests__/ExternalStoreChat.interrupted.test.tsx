import { act, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { jsonResponse, messagesSnapshotResponse, renderChat } from './chatTestHarness';

// The 2026-11-29 lab VM run: the Italian cockpit showed the English notice the runner writes
// for a round that ended with no answer. The cockpit now says it from the turn's reason code
// (migration 0164) in the reader's language, and never reads the English text to decide.

const NOTICE =
  '[run interrupted before it produced an answer: the run was stopped; the question above is unanswered — send it again to retry]';

const ITALIAN: Record<string, string> = {
  stopped: 'L’esecuzione è stata fermata',
  timeout: 'Il modello non ha risposto in tempo',
  unavailable: 'Il fornitore del modello non era disponibile o era sovraccarico',
  permission: 'Il fornitore del modello ha rifiutato la richiesta',
  invalid: 'Il fornitore del modello ha respinto la richiesta',
  internal: 'Un errore interno ha fermato l’esecuzione',
};

function serveThread(assistant: Record<string, unknown>) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: unknown) =>
      Promise.resolve(
        url === '/threads/conv-1/messages'
          ? messagesSnapshotResponse([
              { id: 'msg-1', role: 'user', content: 'riassumi il rapporto' },
              { id: 'msg-2', role: 'assistant', content: NOTICE, ...assistant },
            ])
          : jsonResponse([]),
      ),
    ),
  );
  renderChat(<ExternalStoreChat threadId="conv-1" />);
}

describe('an interrupted round in the transcript', () => {
  afterEach(async () => {
    vi.unstubAllGlobals();
    await act(async () => {
      await i18n.changeLanguage('en');
    });
  });

  it.each(Object.entries(ITALIAN))(
    'says the %s reason in Italian and keeps Regenerate',
    async (code, italian) => {
      await act(async () => {
        await i18n.changeLanguage('it');
      });
      serveThread({ interrupted: code });

      const notice = (await screen.findByText(italian, { exact: false })).closest(
        '[data-interrupted-reason]',
      );
      if (notice === null) throw new Error('the notice is not marked with its reason');
      expect(notice.getAttribute('role')).toBe('status');
      expect(notice.getAttribute('data-interrupted-reason')).toBe(code);
      expect(notice.textContent).toContain('rimandala per riprovare');
      expect(screen.queryByText(/run interrupted/)).toBeNull();
      const turn = notice.closest('[data-message-role="assistant"]');
      expect(turn?.querySelector('[aria-label="Rigenera"]')).not.toBeNull();
      expect(turn?.querySelector('[aria-label="Copia"]')).toBeNull();
    },
  );

  it('leaves an unmarked turn as it is, even with the same English sentence', async () => {
    await act(async () => {
      await i18n.changeLanguage('it');
    });
    serveThread({});

    expect(await screen.findByText(/run interrupted before it produced an answer/)).toBeTruthy();
    expect(document.querySelector('[data-interrupted-reason]')).toBeNull();
  });
});
