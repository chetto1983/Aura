import { useActionBarCopy } from '@assistant-ui/core/react';
import { useAuiState } from '@assistant-ui/react';
import { Check, Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { thisDay, toldText } from '../activity/followWords';
import { followsOf } from './followedMail';
import { ACTION_ICON, actionProps } from './messageActionProps';
import { withQuotedWords } from './quoted';
import { useUndelivered } from './useUndelivered';

const copyText = (text: string) => navigator.clipboard.writeText(text);

/** Copy, which says it has copied in the place where it stands. */
export function CopyAction() {
  const { t, i18n } = useTranslation();
  const answer = useAuiState((s) => s.message.role === 'assistant');
  const follows = useAuiState((s) => followsOf(s.message));
  const note = useUndelivered();
  const wordsOf = (text: string) => {
    if (!answer) return text;
    const said =
      follows === undefined
        ? [withQuotedWords(text)]
        : follows.map((mail) => toldText(mail, thisDay(), t, i18n.language));
    return [...said, ...(note === undefined ? [] : [note])].join('\n\n');
  };
  const { copy, disabled, isCopied } = useActionBarCopy({
    copyToClipboard: (text) => copyText(wordsOf(text)),
  });
  const Icon = isCopied ? Check : Copy;
  return (
    <button
      type="button"
      {...actionProps(t(isCopied ? 'display.code.copied' : 'chat.action.copy'))}
      disabled={disabled}
      onClick={copy}
    >
      <Icon {...ACTION_ICON} />
    </button>
  );
}
