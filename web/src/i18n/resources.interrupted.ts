// The `chat.interrupted.*` bundle (migration 0164): what the cockpit says where a round ended
// with no answer, one sentence per reason code the turn records, then what to do about it.
// Nested under `chat` like resources.budget.ts; both locales carry every key (parity gate).

export const chatInterruptedEn = {
  reason: {
    stopped: 'The run was stopped before it produced an answer.',
    timeout: 'The model did not answer in time.',
    unavailable: 'The model provider was unavailable or overloaded.',
    permission: 'The model provider refused the request.',
    invalid: 'The model provider rejected the request.',
    internal: 'An internal error stopped the run before it produced an answer.',
  },
  retry: 'The question above is unanswered: send it again to retry.',
};

export const chatInterruptedIt = {
  reason: {
    stopped: 'L’esecuzione è stata fermata prima di produrre una risposta.',
    timeout: 'Il modello non ha risposto in tempo.',
    unavailable: 'Il fornitore del modello non era disponibile o era sovraccarico.',
    permission: 'Il fornitore del modello ha rifiutato la richiesta.',
    invalid: 'Il fornitore del modello ha respinto la richiesta.',
    internal: 'Un errore interno ha fermato l’esecuzione prima che producesse una risposta.',
  },
  retry: 'La domanda qui sopra è rimasta senza risposta: rimandala per riprovare.',
};
