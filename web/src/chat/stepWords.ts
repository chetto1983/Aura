import { summarizeArgs } from './toolSummary';

/** A step of the work in plain words: the call by its label and subject, else the thinking.
 *  `fileNames` says a file by its name and not its path. */
export function stepWords(
  call: { readonly toolName?: string; readonly argsText?: string } | undefined,
  thinking: string,
  toolLabel: (toolName: string) => string,
  fileNames = false,
): string {
  if (call === undefined) return thinking;
  const name = call.toolName ?? '';
  const detail = summarizeArgs(name, call.argsText ?? '', fileNames);
  return detail === '' ? toolLabel(name) : `${toolLabel(name)}: ${detail}`;
}
