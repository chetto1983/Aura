/** What a bulk action did: the records it changed, those that failed with why, and whether it was
 * stopped before the end. */
export interface BulkResult {
  readonly succeeded: readonly string[];
  readonly failed: readonly { readonly id: string; readonly error: unknown }[];
  readonly stopped: boolean;
}

/** Runs `act` on each record in turn, as the person's own single writes: one at a time, so the
 * CRM's rate limit and the agent's share are kept, and a stop takes effect before the next one. */
export async function runEach(
  ids: readonly string[],
  act: (id: string) => Promise<unknown>,
  shouldStop: () => boolean,
  onProgress: (done: number) => void,
): Promise<BulkResult> {
  const succeeded: string[] = [];
  const failed: { id: string; error: unknown }[] = [];
  for (const [index, id] of ids.entries()) {
    if (shouldStop()) return { succeeded, failed, stopped: true };
    try {
      await act(id);
      succeeded.push(id);
    } catch (error) {
      failed.push({ id, error });
    }
    onProgress(index + 1);
  }
  return { succeeded, failed, stopped: false };
}
