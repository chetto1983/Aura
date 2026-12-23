import type { ComponentProps } from 'react';
import { MessagePrimitive, useAuiState } from '@assistant-ui/react';
import { workSlots, type WorkMessage, type WorkSlot } from './toolGrouping';
import { WorkGroup } from './WorkLine';

/**
 * A message's parts as the thread shows them: each run of work as one, drawn where it begins, and
 * the rest on their own through `components`. Not MessagePrimitive.Parts, which mounts what a part
 * draws under that part: the history that replaces a live run at its end takes the run's first
 * reasoning away, and the line, its focus and an open MCP view would be mounted anew.
 */
export function WorkParts({
  components,
}: Pick<ComponentProps<typeof MessagePrimitive.PartByIndex>, 'components'>) {
  // A string, for the state to compare: the layout is new at every frame.
  const slots = useAuiState((s) =>
    JSON.stringify(
      workSlots(s.thread.messages as unknown as readonly WorkMessage[], s.message.index),
    ),
  );
  return (JSON.parse(slots) as readonly WorkSlot[]).map(({ key, index, run }) =>
    run ? (
      <WorkGroup key={key} index={index} />
    ) : (
      <MessagePrimitive.PartByIndex key={key} index={index} components={components} />
    ),
  );
}
