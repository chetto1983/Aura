import { useCallback, useMemo } from 'react';
import { flushSync } from 'react-dom';
import { ComposerPrimitive, useAui } from '@assistant-ui/react';
import type { TriggerItem } from '@assistant-ui/react';
import {
  BookOpen,
  Eraser,
  Scissors,
  Sparkles,
  SquareTerminal,
  type LucideIcon,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { ComposerSkillRow } from './api';
import {
  CLEAR_COMMAND,
  COMMAND_ITEM_TYPE,
  COMPOSER_COMMANDS,
  commandTriggerItem,
} from './commands';
import {
  SKILL_TRIGGER_CHAR,
  createSkillDirectiveFormatter,
  createSkillTriggerAdapter,
  withoutCommandMark,
} from './skillTrigger';
import { cn } from '@/lib/utils';

// SkillPicker: the '/' menu of skills and commands, rendered by
// ComposerPrimitive.TriggerPopover.
//
// This file is presentation ONLY. Trigger detection, the open/close lifecycle, keyboard
// navigation (arrows / Enter / Escape), the highlighted-item bookkeeping, scroll-into-view
// and the listbox/option ARIA all belong to the primitive; the popover renders a
// role="listbox" wrapper when open and nothing at all when closed. What used to live here —
// a wrap-around active index, an Escape latch, a key→action map and a hand-written
// aria-activedescendant — was the library's half of the job, and it is where '/pdf' came to
// pin docx.
//
// Server strings render as auto-escaped React text nodes: zero HTML-injection surface.

const SKILL_ICON_FOR_TYPE: Partial<Record<string, LucideIcon>> = {
  instruction: BookOpen,
  executable: SquareTerminal,
};

function iconFor(item: TriggerItem): LucideIcon {
  if (item.type === COMMAND_ITEM_TYPE) return item.id === CLEAR_COMMAND ? Eraser : Scissors;
  const skillType = item.metadata?.skillType;
  return (typeof skillType === 'string' ? SKILL_ICON_FOR_TYPE[skillType] : undefined) ?? Sparkles;
}

export interface SkillPickerProps {
  readonly skills: readonly ComposerSkillRow[];
  readonly disabled?: boolean;
  /** Runs the chosen command by name. Absent ⇒ the composer was mounted without a thread to
   * act on, so no command is offered at all rather than offered and inert. */
  readonly onCommand?: ((name: string) => void) | undefined;
  /** Puts focus and the caret back in the composer after a selection, at `at` or at the end — see
   * execute. */
  readonly onSelect?: ((at?: number) => void) | undefined;
}

export function SkillPicker({ skills, disabled = false, onCommand, onSelect }: SkillPickerProps) {
  const { t } = useTranslation();
  const aui = useAui();
  // Not on the function: the page makes it again at every piece of an answer, and a new list puts
  // the highlight back on the first row.
  const runsCommands = onCommand !== undefined;
  const commands = useMemo(
    () =>
      !runsCommands
        ? []
        : COMPOSER_COMMANDS.map((command) =>
            commandTriggerItem(command, (key) => t(`chat.skillPicker.${key}`)),
          ),
    [runsCommands, t],
  );
  const adapter = useMemo(() => createSkillTriggerAdapter(skills, commands), [skills, commands]);
  const formatter = useMemo(() => createSkillDirectiveFormatter(skills), [skills]);

  // The behavior primitive inserts the serialized directive and THEN calls this
  // (triggerSelectionResource: kind 'action' → insertDirective, onExecute). For a skill that
  // is the whole point — '/pdf ' is the turn the operator sends. A command is no part of the
  // message, so the executor takes its word back out, and every other word stays: the person may
  // have written the next question already. Flushed, so that the caret goes into the new text.
  // The primitive derives "menu open" from the trigger it detects at the CURSOR, and the
  // cursor only ever moves when the textarea itself reports it (ComposerInput forwards
  // onChange/onSelect). A pick made with the MOUSE never touches the textarea, so the cursor
  // stays where the operator stopped typing — inside '/creator' — and the menu re-detects its
  // own trigger and stays open over the message it just wrote. Keyboard Enter does not show
  // it because the textarea is focused and reports the caret. Returning focus and the caret
  // is the composer's job either way: after picking a skill the operator keeps typing.
  const execute = useCallback(
    (item: TriggerItem) => {
      if (item.type === COMMAND_ITEM_TYPE && onCommand !== undefined) {
        const { text, at } = withoutCommandMark(aui.composer.getState().text);
        flushSync(() => {
          aui.composer.setText(text);
        });
        onSelect?.(at);
        onCommand(item.id);
        return;
      }
      onSelect?.();
    },
    [aui, onCommand, onSelect],
  );

  // D-09 degrade: with nothing to list the trigger is not registered at all, so '/' stays a
  // literal character instead of opening an empty menu.
  if (skills.length === 0 && commands.length === 0) return null;

  return (
    <ComposerPrimitive.TriggerPopover
      char={SKILL_TRIGGER_CHAR}
      adapter={adapter}
      aria-label={t('chat.skillPicker.skillsHeader')}
      className="absolute bottom-full left-0 z-50 mb-2 w-full min-w-[16rem] max-w-md overflow-hidden rounded-xl border border-border bg-surface-2 shadow-[var(--shadow-popover)]"
    >
      <ComposerPrimitive.TriggerPopover.Action formatter={formatter} onExecute={execute} />
      <ComposerPrimitive.TriggerPopoverItems className="max-h-72 overflow-y-auto p-1.5">
        {(items) =>
          items.map((item, index) => {
            const Icon = iconFor(item);
            return (
              <ComposerPrimitive.TriggerPopoverItem
                key={item.id}
                item={item}
                index={index}
                disabled={disabled}
                className={cn(
                  'flex w-full items-start gap-2.5 rounded-lg px-2 py-1.5 text-left transition-colors',
                  'hover:bg-surface-3/60 data-[highlighted]:bg-surface-3',
                )}
              >
                <Icon
                  data-icon
                  aria-hidden="true"
                  className={cn(
                    'mt-0.5 size-4 shrink-0',
                    item.type === COMMAND_ITEM_TYPE ? 'text-accent-text' : 'text-text-faint',
                  )}
                />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[13px] font-medium text-text">
                    {item.label}
                  </span>
                  {item.description !== undefined && item.description.length > 0 ? (
                    <span className="block truncate text-[11px] text-text-muted">
                      {item.description}
                    </span>
                  ) : null}
                </span>
              </ComposerPrimitive.TriggerPopoverItem>
            );
          })
        }
      </ComposerPrimitive.TriggerPopoverItems>
    </ComposerPrimitive.TriggerPopover>
  );
}
