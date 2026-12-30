import { useActionBarCopy } from '@assistant-ui/core/react';
import { useAuiState } from '@assistant-ui/react';
import { Check, Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ACTION_ICON, actionProps } from './messageActionProps';
import { withQuotedWords } from './quoted';

const copyText = (text: string) => navigator.clipboard.writeText(text);
const copyAnswer = (text: string) => copyText(withQuotedWords(text));

/** Copy, which says it has copied in the place where it stands. */
export function CopyAction() {
  const { t } = useTranslation();
  const answer = useAuiState((s) => s.message.role === 'assistant');
  const { copy, disabled, isCopied } = useActionBarCopy({
    copyToClipboard: answer ? copyAnswer : copyText,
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
