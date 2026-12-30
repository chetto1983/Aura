import { summarizeArgs } from './toolSummary';

/** A step of the work in plain words: the call by its label and subject, else the thinking. */
export function stepWords(
  call: { readonly toolName?: string; readonly argsText?: string } | undefined,
  thinking: string,
  toolLabel: (toolName: string) => string,
): string {
  if (call === undefined) return thinking;
  const name = call.toolName ?? '';
  const detail = summarizeArgs(name, call.argsText ?? '');
  return detail === '' ? toolLabel(name) : `${toolLabel(name)}: ${detail}`;
}
