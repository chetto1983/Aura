/**
 * What a person typed in a field, verbatim, and what the field held when they started (`base`, as
 * the save would write it). The two together say whether it is their text or only the server's,
 * written their way: "a, " over a list that reads "a" is not a change.
 */
export interface Draft {
  readonly typed: string;
  readonly base: string;
}

/** The text as the save would write it: blanks and empty entries are not a change. */
type Clean = (text: string) => string;

/** Whether the field still shows the draft: not once the server has moved on under a text that
 * changes nothing of what it said before. */
function holds(draft: Draft | undefined, stored: string, clean: Clean): draft is Draft {
  return draft !== undefined && (clean(stored) === draft.base || clean(draft.typed) !== draft.base);
}

export function shownText(draft: Draft | undefined, stored: string, clean: Clean): string {
  return holds(draft, stored, clean) ? draft.typed : stored;
}

/** Whether saving this field would change something. */
export function isEdited(draft: Draft | undefined, stored: string, clean: Clean): boolean {
  return holds(draft, stored, clean) && clean(draft.typed) !== clean(stored);
}

export function typedInto(
  draft: Draft | undefined,
  typed: string,
  stored: string,
  clean: Clean,
): Draft {
  return { typed, base: holds(draft, stored, clean) ? draft.base : clean(stored) };
}

/**
 * The draft once a save that sent `sent` has answered `kept`: gone if nothing was typed since, or
 * else still the person's, now measured against what was saved, even where it reads like the old.
 */
export function afterSave(
  draft: Draft | undefined,
  sent: string,
  kept: string,
  clean: Clean,
): Draft | undefined {
  if (draft === undefined || draft.typed === sent) return undefined;
  return { typed: draft.typed, base: clean(kept) };
}
