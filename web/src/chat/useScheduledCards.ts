import { useAuiState } from '@assistant-ui/react';
import type { DisplayScheduledTask } from './displays/types';
import { scheduledUnder } from './scheduledCards';
import type { WorkMessage } from './toolGrouping';

/** The cards of the tasks the answer ending in this message scheduled. */
export function useScheduledCards(): readonly DisplayScheduledTask[] {
  // A string, for the state to compare.
  const cards = useAuiState((s) =>
    JSON.stringify(
      scheduledUnder(s.thread.messages as unknown as readonly WorkMessage[], s.message.index),
    ),
  );
  return JSON.parse(cards) as readonly DisplayScheduledTask[];
}
