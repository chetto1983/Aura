import { FileText, Share2, Volume2, VolumeX } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useVoiceMode } from '../chat/voice/voiceModeContext';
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

/** What the chat's own controls row holds from 48rem up: voice, share and artifacts. */
export function ConversationSheet({
  open,
  onClose,
  onShareOpen,
  onShowList,
}: ConversationSheetProps) {
  const { t } = useTranslation();
  const { caps, voiceMode, toggleVoiceMode } = useVoiceMode();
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
      </div>
    </Drawer>
  );
}
