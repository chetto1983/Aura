import { FileText, Share2, Users, Volume2, VolumeX } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useVoiceMode } from '../chat/voice/voiceModeContext';
import { activeWorkers, useWatchWorker } from '../chat/workers/workerWatchControls';
import { Drawer } from './Drawer';
import { SHEET_ROW } from './sheetRow';
import { Button } from '@/components/ui/button';

interface ConversationSheetProps {
  readonly open: boolean;
  readonly onClose: () => void;
  /** Undefined where the chat is not shared whole: the main one, which never ends. */
  readonly onShareOpen: (() => void) | undefined;
  readonly onShowList: () => void;
}

/** What the chat's own controls row holds from 48rem up: voice, share, artifacts and agents. */
export function ConversationSheet({
  open,
  onClose,
  onShareOpen,
  onShowList,
}: ConversationSheetProps) {
  const { t } = useTranslation();
  const { caps, voiceMode, toggleVoiceMode } = useVoiceMode();
  const { workers, statuses, watchWorker } = useWatchWorker();
  const active = activeWorkers(workers, statuses);
  const last = active.at(-1);
  // The sheet closes first, so what a row opens takes its place instead of covering it.
  const choose = (action: () => void) => () => {
    onClose();
    action();
  };

  return (
    <Drawer open={open} side="bottom" title={t('phone.conversation.actions')} onClose={onClose}>
      <div className="flex flex-col gap-1 p-2">
        {caps.tts && caps.stt ? (
          <Button
            type="button"
            variant="ghost"
            aria-pressed={voiceMode}
            onClick={choose(toggleVoiceMode)}
            className={SHEET_ROW}
          >
            {voiceMode ? <Volume2 aria-hidden="true" /> : <VolumeX aria-hidden="true" />}
            {t(voiceMode ? 'chat.voiceMode.on' : 'chat.voiceMode.off')}
          </Button>
        ) : null}
        {onShareOpen === undefined ? null : (
          <Button type="button" variant="ghost" onClick={choose(onShareOpen)} className={SHEET_ROW}>
            <Share2 aria-hidden="true" />
            {t('share.toggle.label')}
          </Button>
        )}
        <Button type="button" variant="ghost" onClick={choose(onShowList)} className={SHEET_ROW}>
          <FileText aria-hidden="true" />
          {t('artifacts.title')}
        </Button>
        {last === undefined ? null : (
          <Button
            type="button"
            variant="ghost"
            onClick={choose(() => {
              watchWorker(last.child_id);
            })}
            className={SHEET_ROW}
          >
            <Users aria-hidden="true" />
            {t('swarm.openAgents')}
            <span className="ml-auto text-[0.8rem] text-accent-text">
              {t('swarm.activeCount', { count: active.length })}
            </span>
          </Button>
        )}
      </div>
    </Drawer>
  );
}
