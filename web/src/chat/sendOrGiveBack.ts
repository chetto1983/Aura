import { streamRunResilient } from './sseResume';
import { giveBackUnsent } from './unsentText';

/** Sends one message. The composer let go of its text at the send: when the server did not take it
 * (no signal, a refusal, Aura restarting) the text goes back to its conversation. */
export async function sendOrGiveBack(opts: Parameters<typeof streamRunResilient>[0]) {
  let taken: boolean | undefined;
  const { onBusy } = opts;
  try {
    return await streamRunResilient({
      ...opts,
      onUnreached: () => {
        taken = false;
      },
      ...(onBusy === undefined
        ? {}
        : {
            onBusy: async () => {
              const joined = await onBusy();
              if (joined) taken = true;
              return joined;
            },
          }),
      onRunId: (runId) => {
        taken = true;
        opts.onRunId?.(runId);
      },
      // The history read again after a recovery: the server had the message.
      onSnapshotReplace: (messages) => {
        taken = true;
        opts.onSnapshotReplace?.(messages);
      },
    });
  } finally {
    // Left or stopped with the request on its way, it is as good as taken: giving it back would
    // offer a message that is most likely in the conversation already.
    if (!(taken ?? opts.signal.aborted)) giveBackUnsent(opts.threadId, opts.userText);
  }
}
