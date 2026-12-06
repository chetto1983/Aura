import type { CRMStage, CRMStageChange } from './settingsApi';

/** A stage as the settings edit it: an existing one keeps its id, a new one has none. */
export interface DraftStage {
  readonly key: string;
  readonly id?: string;
  readonly name: string;
}

export type DraftProblem = 'blank' | 'duplicate' | 'move' | 'unchanged';

export function draftOf(stages: readonly CRMStage[]): DraftStage[] {
  return stages.map((stage) => ({ key: stage.id, id: stage.id, name: stage.name }));
}

/** The stages read that the draft leaves out. */
export function removedStages(
  stages: readonly CRMStage[],
  draft: readonly DraftStage[],
): CRMStage[] {
  const kept = new Set(draft.map((stage) => stage.id));
  return stages.filter((stage) => !kept.has(stage.id));
}

/** A removed stage's deals can move only to a stage that stays and already exists. */
export function moveTargets(draft: readonly DraftStage[]): DraftStage[] {
  return draft.filter((stage) => stage.id !== undefined);
}

export function moveDraft(draft: readonly DraftStage[], from: number, to: number): DraftStage[] {
  if (to < 0 || to >= draft.length) return [...draft];
  const next = [...draft];
  const [stage] = next.splice(from, 1);
  if (stage !== undefined) next.splice(to, 0, stage);
  return next;
}

/** What stops a save, the first one found: a blank name, two stages named alike (Relaticle
 * ignores case), a removed stage whose deals have nowhere to go, or nothing changed. */
export function draftProblem(
  stages: readonly CRMStage[],
  draft: readonly DraftStage[],
  moves: Readonly<Record<string, string>>,
): DraftProblem | null {
  const names = draft.map((stage) => stage.name.trim());
  if (draft.length === 0 || names.some((name) => name === '')) return 'blank';
  if (new Set(names.map((name) => name.toLocaleLowerCase())).size !== names.length)
    return 'duplicate';
  const targets = new Set(moveTargets(draft).map((stage) => stage.id));
  const removed = removedStages(stages, draft);
  if (removed.some((stage) => stage.deals > 0 && !targets.has(moves[stage.id]))) return 'move';
  const same =
    removed.length === 0 &&
    draft.length === stages.length &&
    draft.every(
      (stage, index) => stage.id === stages[index]?.id && names[index] === stages[index]?.name,
    );
  return same ? 'unchanged' : null;
}

/** The change to send: every stage in order, the removed ones, and where their deals go. */
export function stageChange(
  stages: readonly CRMStage[],
  draft: readonly DraftStage[],
  moves: Readonly<Record<string, string>>,
): CRMStageChange {
  const read = new Map(stages.map((stage) => [stage.id, stage.name]));
  const removed = removedStages(stages, draft);
  const replacements: Record<string, string> = {};
  for (const stage of removed) {
    const target = moves[stage.id];
    if (stage.deals > 0 && target !== undefined) replacements[stage.id] = target;
  }
  return {
    options: draft.map((stage) =>
      stage.id === undefined
        ? { name: stage.name.trim() }
        : { id: stage.id, name: stage.name.trim(), was: read.get(stage.id) ?? '' },
    ),
    removed: removed.map((stage) => stage.id),
    replacements,
  };
}
