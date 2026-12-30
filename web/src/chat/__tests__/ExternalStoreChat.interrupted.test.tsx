import { act, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { VoiceModeContext, type VoiceModeState } from '../voice/voiceModeContext';
import { jsonResponse, messagesSnapshotResponse, renderChat } from './chatTestHarness';

// The 2026-11-29 lab VM run: the Italian cockpit showed the English notice the runner writes
// for a round that ended with no answer. The cockpit now says it from the turn's reason code
// (migration 0164) in the reader's language, and never reads the English text to decide.

const NOTICE =
  '[run interrupted before it produced an answer: the run was stopped; the question above is unanswered — send it again to retry]';

const ITALIAN: Record<string, string> = {
  stopped: 'Mi sono fermata prima di rispondere',
  timeout: 'Il modello non ha risposto in tempo',
  unavailable: 'Il fornitore del modello non era disponibile o era sovraccarico',
  permission: 'Il fornitore del modello ha rifiutato la richiesta',
  credit: 'Il credito del conto del modello è finito',
  invalid: 'Il fornitore del modello ha respinto la richiesta',
  internal: 'Un errore interno ha fermato l’esecuzione',
};

// Read aloud renders only with text-to-speech available, so the thread runs with it on: the
// ordinary answer beside the notice shows it, which is what makes its absence on the notice mean
// something.
const TTS_ON: VoiceModeState = {
  caps: { tts: true, stt: false },
  voiceMode: false,
  turnWasDictated: false,
  toggleVoiceMode: () => undefined,
  markTurnDictated: () => undefined,
  clearTurnDictated: () => undefined,
};

type Rows = readonly Record<string, unknown>[];

/** The thread, with the calls of the interrupted turn and the turns before it. */
function serveThread(assistant: Record<string, unknown>, calls: Rows = [], before: Rows = []) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: unknown) =>
      Promise.resolve(
        url === '/threads/conv-1/messages?from=1'
          ? messagesSnapshotResponse([
              ...before,
              { id: 'msg-1', role: 'user', content: 'riassumi il rapporto' },
              ...calls,
              { id: 'msg-2', role: 'assistant', content: NOTICE, ...assistant },
              { id: 'msg-3', role: 'user', content: 'riassumi il rapporto' },
              { id: 'msg-4', role: 'assistant', content: 'Ecco il riassunto.' },
            ])
          : jsonResponse([]),
      ),
    ),
  );
  renderChat(
    <VoiceModeContext.Provider value={TTS_ON}>
      <ExternalStoreChat threadId="conv-1" />
    </VoiceModeContext.Provider>,
  );
}

async function switchTo(language: 'en' | 'it') {
  await act(async () => {
    await i18n.changeLanguage(language);
  });
}

function turnOf(element: Element): Element {
  const turn = element.closest('[data-message-role="assistant"]');
  if (turn === null) throw new Error('not inside an assistant turn');
  return turn;
}

describe('an interrupted round in the transcript', () => {
  afterEach(async () => {
    vi.unstubAllGlobals();
    await switchTo('en');
  });

  it.each(Object.entries(ITALIAN))(
    'says the %s reason in Italian and keeps only Regenerate',
    async (code, italian) => {
      await switchTo('it');
      serveThread({ interrupted: code });

      const notice = (await screen.findByText(italian, { exact: false })).closest(
        '[data-interrupted-reason]',
      );
      if (notice === null) throw new Error('the notice is not marked with its reason');
      expect(notice.getAttribute('role')).toBe('status');
      expect(notice.getAttribute('data-interrupted-reason')).toBe(code);
      expect(notice.textContent).toContain(
        code === 'stopped' ? 'Rimanda la domanda quando vuoi.' : 'rimandala per riprovare',
      );
      expect(screen.queryByText(/run interrupted/)).toBeNull();
      const turn = turnOf(notice);
      expect(turn.querySelector('[aria-label="Rigenera"]')).not.toBeNull();
      expect(turn.querySelector('[aria-label="Copia"]')).toBeNull();
      expect(turn.querySelector('[aria-label="Leggi ad alta voce"]')).toBeNull();
      const answer = turnOf(screen.getByText('Ecco il riassunto.'));
      expect(answer.querySelector('[aria-label="Leggi ad alta voce"]')).not.toBeNull();
    },
  );

  it('says it in English for an English reader', async () => {
    serveThread({ interrupted: 'unavailable' });

    const notice = (
      await screen.findByText('The model provider was unavailable or overloaded.', { exact: false })
    ).closest('[data-interrupted-reason]');
    expect(notice?.textContent).toBe(
      'The model provider was unavailable or overloaded. The question above is unanswered: send it again to retry.',
    );
    expect(screen.queryByText(/run interrupted/)).toBeNull();
  });

  // Whoever sends the question again after a turn that sent a mail sends the mail twice.
  const mailCall = (outcome: Record<string, unknown>): Rows => [
    {
      id: 'msg-11',
      role: 'assistant',
      toolCalls: [
        { id: 'm', type: 'function', function: { name: 'mail__send_message', arguments: '{}' } },
      ],
    },
    { id: 'msg-12', role: 'tool', toolCallId: 'm', content: 'result', ...outcome },
  ];
  const noticeText = async () => {
    await screen.findByText('Ecco il riassunto.');
    return document.querySelector('[data-interrupted-reason]')?.textContent ?? '';
  };
  const UNKNOWN = { isError: true, outcomeUnknown: true };

  it.each([
    ['it', 'was made', {}, 'i passi qui sopra mostrano che cosa è stato fatto'],
    ['en', 'was made', {}, 'the steps above show what was done'],
    ['en', 'failed', { isError: true }, 'the steps above show what was done'],
    ['en', 'has no known result', UNKNOWN, 'the steps above show what was done'],
  ] as const)(
    'in %s, when a call of the turn %s, says what was done and not to send it again',
    async (language, _name, outcome, words) => {
      await switchTo(language);
      serveThread({ interrupted: 'internal' }, mailCall(outcome));
      const text = await noticeText();
      expect(text).toContain(words);
      expect(text).not.toMatch(/rimanda|riprova|again|retry/i);
    },
  );

  it.each([
    ['refused', { isError: true, refused: true }],
    ['never run', { held: true }],
  ])('still asks to send again when its only call was %s', async (_name, outcome) => {
    serveThread({ interrupted: 'internal' }, mailCall(outcome));
    expect(await noticeText()).toContain('send it again to retry');
  });

  it('still asks to send again when only the turn before did something', async () => {
    serveThread(
      { interrupted: 'internal' },
      [],
      [{ id: 'msg-10', role: 'user', content: 'prima' }, ...mailCall({})],
    );
    expect(await noticeText()).toContain('send it again to retry');
  });

  it('leaves an unmarked turn as it is, even with the same English sentence', async () => {
    await switchTo('it');
    serveThread({});

    expect(await screen.findByText(/run interrupted before it produced an answer/)).toBeTruthy();
    expect(document.querySelector('[data-interrupted-reason]')).toBeNull();
  });
});
