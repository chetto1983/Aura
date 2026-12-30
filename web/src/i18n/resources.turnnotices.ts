import { chatBudgetEn, chatBudgetIt } from './resources.budget';
import {
  chatInterruptedEn,
  chatInterruptedIt,
  chatStopEn,
  chatStopIt,
} from './resources.interrupted';
import { chatSteerEn, chatSteerIt } from './resources.steer';

// The thread-level notices a turn can raise — a redirected steer (Phase 52), a budget trip
// (amendment #188) and a round that ended with no answer (migration 0164) — grouped so
// resources.ts spreads one object per locale under `chat` and stays under the 600-LOC cap it
// sits right against.
export const chatTurnNoticesEn = {
  steer: chatSteerEn,
  budget: chatBudgetEn,
  interrupted: chatInterruptedEn,
  stop: chatStopEn,
  earlier: {
    loading: 'Loading earlier messages…',
    retry: 'Try loading earlier messages again',
  },
  later: {
    loading: 'Loading later messages…',
    retry: 'Try loading later messages again',
  },
  backToLatest: 'Back to the latest',
  undelivered: "I couldn't reach you on {{channel}}.",
};
export const chatTurnNoticesIt = {
  steer: chatSteerIt,
  budget: chatBudgetIt,
  interrupted: chatInterruptedIt,
  stop: chatStopIt,
  earlier: {
    loading: 'Carico i messaggi precedenti…',
    retry: 'Riprova a caricare i messaggi precedenti',
  },
  later: {
    loading: 'Carico i messaggi successivi…',
    retry: 'Riprova a caricare i messaggi successivi',
  },
  backToLatest: 'Torna ai più recenti',
  // Telegram and what is exported say it from internal/agent/trust.go.
  undelivered: 'Non sono riuscita ad avvisarti su {{channel}}.',
};
