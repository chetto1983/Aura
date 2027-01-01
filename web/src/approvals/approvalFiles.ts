import type { TFunction } from 'i18next';
import { approvalEn } from '../i18n/resources.approval';
import type { ApprovalPresentation } from './useApprovals';

/** A file the call sends, as the server read it (internal/approvaltext/files.go): `mime` is what its
 *  content is, whatever its name says, and `arg` the argument it stands in. */
export interface CardFile {
  readonly arg: string;
  readonly name: string;
  readonly mime: string;
  readonly size: number;
}

/** The files of one argument, each with its number in the call, which its picture is asked by. */
export interface FileGroup {
  readonly label: string;
  readonly files: readonly { readonly file: CardFile; readonly n: number }[];
}

function isCardFile(value: unknown): value is CardFile {
  if (typeof value !== 'object' || value === null) return false;
  const { arg, name, mime, size } = value as Partial<Record<keyof CardFile, unknown>>;
  return (
    typeof arg === 'string' &&
    typeof name === 'string' &&
    typeof mime === 'string' &&
    typeof size === 'number'
  );
}

/** The files a card lists; null when it lists some that do not read, and must not be drawn without
 *  them. */
export function cardFiles({ params }: ApprovalPresentation): readonly CardFile[] | null {
  if (params.files === undefined) return [];
  try {
    const files: unknown = JSON.parse(params.files);
    return Array.isArray(files) && files.length > 0 && files.every(isCardFile) ? files : null;
  } catch {
    return null;
  }
}

/** The files by argument, under the word for it and "File" when there is none. Which file goes where is
 *  part of what is approved, so among several arguments one with no word is named beside it. */
export function fileGroups(files: readonly CardFile[], t: TFunction): readonly FileGroup[] {
  const groups: { arg: string; files: { file: CardFile; n: number }[] }[] = [];
  files.forEach((file, n) => {
    const last = groups.at(-1);
    if (last?.arg === file.arg) last.files.push({ file, n });
    else groups.push({ arg: file.arg, files: [{ file, n }] });
  });
  return groups.map(({ arg, files: listed }) => {
    if (Object.hasOwn(approvalEn.approval.message.fields, arg)) {
      return { label: t(`approval.message.fields.${arg}`), files: listed };
    }
    return {
      label:
        groups.length === 1
          ? t('approval.files.label')
          : t('approval.files.labelOf', { place: arg }),
      files: listed,
    };
  });
}
