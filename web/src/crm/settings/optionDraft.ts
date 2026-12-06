import type { CRMOption, CRMOptionChange } from './settingsApi';

/** An option as the editor changes it: an existing one keeps its id, a new one has none. */
export interface DraftOption {
  readonly key: string;
  readonly id?: string;
  readonly name: string;
}

export type DraftProblem = 'blank' | 'duplicate' | 'move' | 'unchanged';

export function draftOf(options: readonly CRMOption[]): DraftOption[] {
  return options.map((option) => ({ key: option.id, id: option.id, name: option.name }));
}

/** The options read that the draft leaves out. */
export function removedOptions(
  options: readonly CRMOption[],
  draft: readonly DraftOption[],
): CRMOption[] {
  const kept = new Set(draft.map((option) => option.id));
  return options.filter((option) => !kept.has(option.id));
}

/** A removed option's records can move only to an option that stays and already exists. */
export function moveTargets(draft: readonly DraftOption[]): DraftOption[] {
  return draft.filter((option) => option.id !== undefined);
}

export function moveDraft(draft: readonly DraftOption[], from: number, to: number): DraftOption[] {
  if (to < 0 || to >= draft.length) return [...draft];
  const next = [...draft];
  const [option] = next.splice(from, 1);
  if (option !== undefined) next.splice(to, 0, option);
  return next;
}

/** What stops a save, the first one found: a blank name, two options named alike (Relaticle
 * ignores case), a removed option whose records have nowhere to go, or nothing changed. */
export function draftProblem(
  options: readonly CRMOption[],
  draft: readonly DraftOption[],
  moves: Readonly<Record<string, string>>,
): DraftProblem | null {
  const names = draft.map((option) => option.name.trim());
  if (draft.length === 0 || names.some((name) => name === '')) return 'blank';
  if (new Set(names.map((name) => name.toLocaleLowerCase())).size !== names.length)
    return 'duplicate';
  const targets = new Set(moveTargets(draft).map((option) => option.id));
  const removed = removedOptions(options, draft);
  if (removed.some((option) => option.records > 0 && !targets.has(moves[option.id]))) return 'move';
  const same =
    removed.length === 0 &&
    draft.length === options.length &&
    draft.every(
      (option, index) => option.id === options[index]?.id && names[index] === options[index]?.name,
    );
  return same ? 'unchanged' : null;
}

/** The change to send: every option in order, the removed ones, and where their records go. */
export function optionChange(
  options: readonly CRMOption[],
  draft: readonly DraftOption[],
  moves: Readonly<Record<string, string>>,
): CRMOptionChange {
  const read = new Map(options.map((option) => [option.id, option.name]));
  const removed = removedOptions(options, draft);
  const replacements: Record<string, string> = {};
  for (const option of removed) {
    const target = moves[option.id];
    if (option.records > 0 && target !== undefined) replacements[option.id] = target;
  }
  return {
    options: draft.map((option) =>
      option.id === undefined
        ? { name: option.name.trim() }
        : { id: option.id, name: option.name.trim(), was: read.get(option.id) ?? '' },
    ),
    removed: removed.map((option) => option.id),
    replacements,
  };
}
