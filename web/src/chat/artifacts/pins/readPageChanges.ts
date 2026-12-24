import type { Target } from './targetName';

/** One change of a packed message. `n` is null for the page as a whole. */
export interface PageChange {
  readonly n: number | null;
  readonly target: Target | null;
  readonly note: string;
}

export interface PageChanges {
  readonly fileName: string;
  readonly changes: readonly PageChange[];
}

const HEAD = /^Pinned comments on (.+?)(?:, version \d+ of \d+)?\.(?:\nDelivered file: .+)?$/;
const BLOCK = /^Comment (?:(\d+)|on the whole page)$/;
const TARGET = /^(?:<([^>\s]*)>)?(?: ?"([\s\S]*)")?$/;

function targetOf(line: string): Target {
  if (line.startsWith('area on the page')) return { kind: 'area' };
  const [, tag, text] = TARGET.exec(line) ?? [];
  return {
    kind: 'element',
    ...(tag === undefined ? {} : { tag }),
    ...(text === undefined ? {} : { text }),
  };
}

const FIELD = /^(?:Target|Selector|Position): /;

function changeOf(block: string): PageChange | null {
  const [title = '', ...lines] = block.split('\n');
  const heading = BLOCK.exec(title);
  if (heading === null) return null;
  // The note is the last field and may have any number of lines, so it is what follows its label.
  const at = lines.findIndex((line) => line.startsWith('Note: '));
  const fields = lines.slice(0, at);
  // Words of the person's that stand anywhere else must not be left out of their message.
  if (at === -1 || !fields.every((line) => FIELD.test(line))) return null;
  const target = fields.find((line) => line.startsWith('Target: '));
  return {
    n: heading[1] === undefined ? null : Number(heading[1]),
    target: heading[1] === undefined ? null : targetOf(target?.slice('Target: '.length) ?? ''),
    note: lines.slice(at).join('\n').slice('Note: '.length),
  };
}

/** What packPins wrote, read back for a person; null for any other text. */
export function readPageChanges(text: string): PageChanges | null {
  if (!text.startsWith('Pinned comments on ')) return null;
  const [head = '', ...rest] = text.split(/\n\n(?=Comment (?:\d+|on the whole page)\n)/);
  const fileName = HEAD.exec(head)?.[1];
  const changes = rest.map(changeOf).filter((change) => change !== null);
  if (fileName === undefined || changes.length === 0 || changes.length !== rest.length) return null;
  return { fileName, changes };
}
