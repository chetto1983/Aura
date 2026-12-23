import { useSyncExternalStore } from 'react';
import { getJSON } from '../api/json';
import { argPairs, argsText } from './approvalArgs';
import type { Approval } from './useApprovals';

// The corrections of the messages that wait to be sent, by their approval's token (spec 2026-12-22
// "edit before sending"). They live above the cards, so a card drawn again, or in two places, shows
// the same text. They never leave this page before the send, and go with their approval
// (keepEdits).

/** A message's texts by field, in the card's order. */
export type Texts = Readonly<Record<string, string>>;

export interface MessageEdit {
  readonly reading: boolean;
  readonly failed: boolean;
  /** The texts as the call has them, once read: whole, where the card cuts a long one. */
  readonly whole?: Texts;
  /** What was saved over them: the changed ones alone, since a field nobody touched has to leave
   *  exactly as it was written. */
  readonly saved: Texts;
  /** Every text as it is being written; absent while the fields are closed. */
  readonly draft?: Texts;
  /** Its approval went while the fields were open, and what they held with it. */
  readonly lost?: boolean;
}

const NO_EDIT: MessageEdit = { reading: false, failed: false, saved: {} };
/** A read that hangs has to end, or the pencil would never say why nothing opens. */
const READ_MS = 20_000;
/** As the server's own subject (toolapprovals.LineRunes). */
const SUBJECT_CHARS = 120;

const edits = new Map<string, MessageEdit>();
const listeners = new Set<() => void>();

function changed() {
  for (const listener of listeners) listener();
}

function put(token: string, edit: MessageEdit) {
  edits.set(token, edit);
  changed();
}

function editOf(token: string): MessageEdit {
  return edits.get(token) ?? NO_EDIT;
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function useMessageEdit(token: string): MessageEdit {
  return useSyncExternalStore(subscribe, () => editOf(token));
}

/** The whole texts of a message that may be corrected, with the line breaks a text field gives
 *  back: compared with any others, a text nobody touched would read as changed. */
async function readTexts(token: string): Promise<Texts> {
  const { fields } = await getJSON<{
    readonly fields: readonly { readonly name: string; readonly value: string }[];
  }>(`/api/approvals/${encodeURIComponent(token)}/message`, AbortSignal.timeout(READ_MS));
  return Object.fromEntries(
    fields.map(({ name, value }) => [name, value.replace(/\r\n?/g, '\n')] as const),
  );
}

/** Opens the fields, on the whole texts: the server is asked for them once. */
export async function openEdit(token: string): Promise<void> {
  const { reading, whole, saved, draft } = editOf(token);
  if (reading || draft !== undefined) return;
  if (whole !== undefined) {
    put(token, { ...NO_EDIT, whole, saved, draft: { ...whole, ...saved } });
    return;
  }
  const asked: MessageEdit = { ...NO_EDIT, reading: true };
  put(token, asked);
  const read = await readTexts(token).then(
    (texts): MessageEdit => ({ ...NO_EDIT, whole: texts, draft: texts }),
    (): MessageEdit => ({ ...NO_EDIT, failed: true }),
  );
  // Answered elsewhere meanwhile, there is nothing left to correct.
  if (edits.get(token) === asked) put(token, read);
}

/** Gives up a read still on its way: once an answer left, fields that open would only hold the next
 *  one back. */
export function dropRead(token: string) {
  if (editOf(token).reading) put(token, NO_EDIT);
}

export function writeField(token: string, name: string, text: string) {
  const edit = editOf(token);
  if (edit.draft !== undefined) put(token, { ...edit, draft: { ...edit.draft, [name]: text } });
}

/** Closes the fields, on what was saved before they opened. */
export function cancelEdit(token: string) {
  const { whole, saved } = editOf(token);
  if (whole !== undefined) put(token, { ...NO_EDIT, whole, saved });
}

/** Closes the fields and keeps what they hold. */
export function saveEdit(token: string) {
  const { whole, draft } = editOf(token);
  if (whole === undefined || draft === undefined) return;
  const saved = Object.fromEntries(
    Object.entries(draft).filter(([name, text]) => text !== whole[name]),
  );
  put(token, { ...NO_EDIT, whole, saved });
}

/** Drops the corrections of every approval that no longer waits. One that was being written is told
 *  as lost until the list after. */
export function keepEdits(waiting: ReadonlySet<string>) {
  const gone = [...edits].filter(([token]) => !waiting.has(token));
  if (gone.length === 0) return;
  for (const [token, { draft }] of gone) {
    if (draft === undefined) edits.delete(token);
    else edits.set(token, { ...NO_EDIT, lost: true });
  }
  changed();
}

/** The first of these approvals that went while its text was being written. */
export function useLostEdit(tokens: readonly string[]): string | undefined {
  return useSyncExternalStore(subscribe, () => tokens.find((token) => editOf(token).lost === true));
}

/** What a card can show of a text, as the server's own does (approvaltext.VisibleText). */
function visibleText(text: string): string {
  return text.replace(/(?![\n\t])[\p{Cc}\p{Cf}]/gu, '');
}

/** The changed fields that would show as nothing, which the server refuses. */
export function blankFields({ whole = {}, draft = {} }: MessageEdit): readonly string[] {
  return Object.entries(draft)
    .filter(([name, text]) => text !== whole[name] && visibleText(text).trim() === '')
    .map(([name]) => name);
}

/** How many characters of a text the card leaves out. */
function cutFrom(text: string, shown: string): number {
  return text === shown ? 0 : Array.from(text).length - Array.from(shown.replace(/…$/, '')).length;
}

function subjectOf(text: string): string {
  const line = visibleText(text).trim().replace(/\s+/g, ' ');
  const chars = Array.from(line);
  return chars.length <= SUBJECT_CHARS ? line : `${chars.slice(0, SUBJECT_CHARS - 1).join('')}…`;
}

/** The approval with these texts in place of the call's, as the server rewrites its card when it is
 *  accepted (approvaltext.WithGatewayArgs). */
export function withTexts(approval: Approval, whole: Texts, texts: Texts): Approval {
  const { message, presentation } = approval;
  const edited = Object.keys(texts).filter((name) => texts[name] !== whole[name]);
  if (edited.length === 0 || message === undefined || presentation === undefined) return approval;
  let omitted = Number(presentation.params.omitted ?? 0);
  const args = argPairs(presentation.params.args ?? '').map(({ name, value }) => {
    if (!edited.includes(name)) return { name, value };
    omitted -= cutFrom(visibleText(whole[name] ?? ''), value);
    return { name, value: visibleText(texts[name] ?? '') };
  });
  const [first = ''] = message.fields;
  const subject = edited.includes(first) ? subjectOf(texts[first] ?? '') : message.subject;
  return {
    ...approval,
    message: { ...message, subject, edited },
    presentation: {
      ...presentation,
      params: {
        ...presentation.params,
        args: argsText(args),
        omitted: omitted > 0 ? String(omitted) : '',
      },
    },
  };
}
