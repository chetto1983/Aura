// The `chat.interrupted.*` bundle (migration 0164): what the cockpit says where a round ended
// with no answer, one sentence per reason code the turn records, then what to do about it.
// Nested under `chat` like resources.budget.ts; both locales carry every key (parity gate).
// `done` takes the place of `retry` when calls of the turn have run: sent again, the question would
// make them twice.

export const chatInterruptedEn = {
  reason: {
    stopped: 'I stopped before answering.',
    timeout: 'The model did not answer in time.',
    unavailable: 'The model provider was unavailable or overloaded.',
    permission: 'The model provider refused the request.',
    credit: 'The model provider’s account has run out of credit: it needs topping up.',
    invalid: 'The model provider rejected the request.',
    internal: 'An internal error stopped the run before it produced an answer.',
  },
  retry: 'The question above is unanswered: send it again to retry.',
  retryStopped: 'Send the question again when you like.',
  stoppedWorked:
    'I stopped before answering. Part of the work is already done: check it before you send the question again.',
  done: 'Aura did part of the work but could not finish the answer: the steps above show what was done.',
};

export const chatStopEn = {
  failed: 'Stop did not go through. Aura may still be working, on what you approved too.',
  again: 'Stop again',
  dismiss: 'Dismiss',
};

export const chatInterruptedIt = {
  reason: {
    stopped: 'Mi sono fermata prima di rispondere.',
    timeout: 'Il modello non ha risposto in tempo.',
    unavailable: 'Il fornitore del modello non era disponibile o era sovraccarico.',
    permission: 'Il fornitore del modello ha rifiutato la richiesta.',
    credit: 'Il credito del conto del modello è finito: va ricaricato.',
    invalid: 'Il fornitore del modello ha respinto la richiesta.',
    internal: 'Un errore interno ha fermato l’esecuzione prima che producesse una risposta.',
  },
  retry: 'La domanda qui sopra è rimasta senza risposta: rimandala per riprovare.',
  retryStopped: 'Rimanda la domanda quando vuoi.',
  stoppedWorked:
    'Mi sono fermata prima di rispondere. Una parte del lavoro è già fatta: controlla prima di rimandare la domanda.',
  done: 'Aura ha fatto parte del lavoro ma non ha potuto finire la risposta: i passi qui sopra mostrano che cosa è stato fatto.',
};

export const chatStopIt = {
  failed:
    'Lo stop non è riuscito. Aura potrebbe essere ancora al lavoro, anche su ciò che hai approvato.',
  again: 'Ferma di nuovo',
  dismiss: 'Chiudi',
};
