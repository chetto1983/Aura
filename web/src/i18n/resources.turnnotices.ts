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
};
export const chatTurnNoticesIt = {
  steer: chatSteerIt,
  budget: chatBudgetIt,
  interrupted: chatInterruptedIt,
  stop: chatStopIt,
};
