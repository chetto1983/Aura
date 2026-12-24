import {
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from 'react';
import { useAui, useAuiState } from '@assistant-ui/react';
import { Paperclip, Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Drawer } from '../../shell/Drawer';
import { useSidePanelSlot } from '../../shell/sidePanelContext';
import { SHEET_ROW } from '../../shell/sheetRow';
import type { ComposerSkillRow } from './api';
import { withSkill } from './skillTrigger';
import { Button } from '@/components/ui/button';

// The composer's one row on a phone: "+" before the text, at most two buttons after it.
const HEADING = 'flex items-center justify-between gap-3 px-3 py-2 text-[0.8rem] text-text-muted';

interface PhoneToolbarStartProps {
  /** The composer's hidden button that opens the file picker. */
  readonly pickerRef: RefObject<HTMLButtonElement | null>;
  readonly locked: boolean;
  readonly skills: readonly ComposerSkillRow[];
  readonly effort: string;
  readonly effortLevels: readonly string[];
  readonly onEffortChange?: ((effort: string) => void) | undefined;
  /** A skill was written into the message: the text field takes the focus back. */
  readonly onSkillChosen: () => void;
}

/** "+" and its sheet: attachments, effort and skills. */
export function PhoneToolbarStart({
  pickerRef,
  locked,
  skills,
  effort,
  effortLevels,
  onEffortChange,
  onSkillChosen,
}: PhoneToolbarStartProps) {
  const { t } = useTranslation();
  const aui = useAui();
  const coverKey = useSidePanelSlot()?.coverKey ?? '';
  // The sheet ends with what it was opened over: the panel can open by itself, and a tapped
  // notification can change the conversation.
  const [openOver, setOpenOver] = useState<string | null>(null);
  // It is outside the fieldset the lock disables, so a card that arrives closes it too.
  if (openOver !== null && (openOver !== coverKey || locked)) setOpenOver(null);
  const open = openOver !== null;
  const skillChosen = useRef(false);
  const effortId = useId();
  const levelId = useId();
  const skillsId = useId();

  // After the sheet has given the focus back to "+", which it does as it closes.
  useEffect(() => {
    if (open || !skillChosen.current) return;
    skillChosen.current = false;
    onSkillChosen();
  }, [open, onSkillChosen]);

  const chooseSkill = (name: string) => {
    aui.composer.setText(withSkill(aui.composer.getState().text, name, skills));
    skillChosen.current = true;
    setOpenOver(null);
  };

  return (
    <>
      <Button
        type="button"
        size="icon"
        variant="ghost"
        aria-label={t('phone.composer.more')}
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={() => {
          setOpenOver(coverKey);
        }}
        className="rounded-full text-text-muted hover:text-text"
      >
        <Plus data-icon aria-hidden="true" className="size-5" />
      </Button>
      <Drawer
        open={open}
        side="bottom"
        title={t('phone.composer.more')}
        onClose={() => {
          setOpenOver(null);
        }}
      >
        <div className="flex flex-col gap-1 p-2">
          <Button
            type="button"
            variant="ghost"
            onClick={() => {
              setOpenOver(null);
              pickerRef.current?.click();
            }}
            className={SHEET_ROW}
          >
            <Paperclip aria-hidden="true" />
            {t('chat.attachments.add')}
          </Button>
          {effortLevels.length > 0 ? (
            <div
              role="group"
              aria-labelledby={`${effortId} ${levelId}`}
              className="border-t border-border"
            >
              <p className={HEADING}>
                <span id={effortId}>{t('chat.composer.effort.ariaLabel')}</span>
                <span id={levelId} className="text-accent-text">
                  {t(`chat.composer.effort.${effort}`)}
                </span>
              </p>
              <div className="flex flex-wrap gap-2 px-1 pb-1">
                {effortLevels.map((level) => (
                  <Button
                    key={level}
                    type="button"
                    variant="ghost"
                    aria-pressed={level === effort}
                    onClick={() => {
                      onEffortChange?.(level);
                    }}
                    className="min-h-12 min-w-12 border border-border aria-pressed:border-accent aria-pressed:bg-surface-3"
                  >
                    {t(`chat.composer.effort.${level}`)}
                  </Button>
                ))}
              </div>
            </div>
          ) : null}
          {skills.length > 0 ? (
            <div role="group" aria-labelledby={skillsId} className="border-t border-border">
              <p id={skillsId} className={HEADING}>
                {t('chat.skillPicker.skillsHeader')}
              </p>
              {skills.map((skill) => (
                <Button
                  key={skill.name}
                  type="button"
                  variant="ghost"
                  onClick={() => {
                    chooseSkill(skill.name);
                  }}
                  className={`${SHEET_ROW} py-2 text-left`}
                >
                  <span className="min-w-0 flex-1">
                    <span className="block truncate">{skill.name}</span>
                    <span className="block truncate text-[0.75rem] font-normal text-text-muted">
                      {skill.description}
                    </span>
                  </span>
                </Button>
              ))}
            </div>
          ) : null}
        </div>
      </Drawer>
    </>
  );
}

// Send and the microphone land where the correction and Stop were: a tap on its way to those must
// not send the draft or start a dictation.
const SWAP_PAUSE_MS = 400;

interface PhoneToolbarEndProps {
  readonly running: boolean;
  readonly dictation: ReactNode;
  readonly steer: ReactNode;
  readonly run: ReactNode;
}

/** The microphone and Send while Aura is idle; the correction and Stop while she works. A
 * dictation a run started under keeps its button, the only way to end it, and the correction
 * waits for it. */
export function PhoneToolbarEnd({ running, dictation, steer, run }: PhoneToolbarEndProps) {
  const dictating = useAuiState((s) => s.composer.dictation != null);
  const hasText = useAuiState((s) => s.composer.text.trim().length > 0);
  const hasFiles = useAuiState((s) => s.composer.attachments.length > 0);
  const wasRunning = useRef(running);
  const endedAt = useRef(-Infinity);
  useLayoutEffect(() => {
    if (wasRunning.current && !running) endedAt.current = performance.now();
    wasRunning.current = running;
  }, [running]);
  return (
    <div
      className="flex items-center gap-1 empty:hidden"
      onClickCapture={(event) => {
        // A key or a screen reader, with no press counted, is aimed at the button it names.
        if (event.detail === 0 || performance.now() - endedAt.current >= SWAP_PAUSE_MS) return;
        event.preventDefault();
        event.stopPropagation();
      }}
    >
      {running && !dictating ? null : dictation}
      {hasText && !dictating ? steer : null}
      {running || hasText || hasFiles ? run : null}
    </div>
  );
}
