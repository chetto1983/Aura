import { browserWords } from './browser/liveBrowserSession';
import { summarizeArgs } from './toolSummary';

/** A call's subject. A browser call's is its site, '' when not known: its arguments name a
 *  session and a whole address. */
export function stepDetail(name: string, argsText: string, site = '', fileNames = false): string {
  return browserWords(name) === null ? summarizeArgs(name, argsText, fileNames) : site;
}

/** A step of the work in plain words: the call by its label and subject, else the thinking.
 *  `fileNames` says a file by its name and not its path. */
export function stepWords(
  call: { readonly toolName?: string; readonly argsText?: string } | undefined,
  thinking: string,
  toolLabel: (toolName: string) => string,
  fileNames = false,
  site = '',
): string {
  if (call === undefined) return thinking;
  const name = call.toolName ?? '';
  const detail = stepDetail(name, call.argsText ?? '', site, fileNames);
  return detail === '' ? toolLabel(name) : `${toolLabel(name)}: ${detail}`;
}
