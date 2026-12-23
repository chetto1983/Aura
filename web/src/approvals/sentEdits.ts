/** A text the person changed in a message before accepting it, as the server's reads and its stream
 *  give it (internal/agui messageEdit): what a card can show of it, up to the card's length. */
export interface SentEdit {
  readonly name: string;
  readonly value: string;
  /** What its length limit left out. */
  readonly omittedChars?: number;
}

export function isSentEdits(value: unknown): value is readonly SentEdit[] {
  return (
    Array.isArray(value) &&
    value.length > 0 &&
    value.every((edit: unknown) => {
      if (typeof edit !== 'object' || edit === null) return false;
      const { name, value: text } = edit as { readonly name?: unknown; readonly value?: unknown };
      return typeof name === 'string' && typeof text === 'string';
    })
  );
}

/** A call's arguments with the texts that were sent. The history keeps the model's own, and the
 *  stream of the run that sends has the changed ones: read through this, both say the same. */
export function sentArgs(argsText: string, edits: readonly SentEdit[]): string {
  let args: unknown;
  try {
    args = JSON.parse(argsText);
  } catch {
    return argsText;
  }
  if (typeof args !== 'object' || args === null || Array.isArray(args)) return argsText;
  const sent = new Map(edits.map((edit) => [edit.name, edit]));
  return JSON.stringify(
    Object.fromEntries(
      Object.entries(args).map(([name, value]) => {
        const edit = sent.get(name);
        return [name, edit === undefined ? value : edit.value + (edit.omittedChars ? '…' : '')];
      }),
    ),
  );
}
